//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameres"
	"golang.org/x/sys/windows"
)

// reuseReadHook 仅用于测试：在复制循环每次写入数据块之后触发，用于稳定验证取消与复制期间源文件篡改。
var reuseReadHook func(path string, offset int64)

// ReuseInput 描述从只读国服本地安装目录向目标 gamedl 缓存独立复制匹配文件的请求。
// 调用方必须持有目标 DestWorkRoot 对应的 gamedl 租约（由 DestEngine 或外部传入），
// 且确保国服源目录与目标目录、目标缓存目录互不重叠。
type ReuseInput struct {
	// SourceRoot 是只读的国服本地安装根目录（必须是本地固定/可移动盘上的绝对路径，拒绝重解析点）。
	SourceRoot string
	// TargetRoot 是待安装或更新的目标游戏根目录（可选；若非空，会额外校验不与 SourceRoot 重叠且现有祖先无重解析点）。
	TargetRoot string
	// DestWorkRoot 是目标 gamedl 缓存工作目录（如 <TargetRoot>\.oddward），必须已由 DestEngine 初始化。
	DestWorkRoot string
	// DestEngine 是已打开的目标 gamedl.Engine，匹配文件将独立写入其 cache/tmp 并经 Publish 校验入库至 cache/blobs。
	DestEngine *gamedl.Engine
	// Targets 是目标清单条目（来自 gameres.ResList 或已核对的 InstallTarget 列表）。
	Targets []InstallTarget
	// Progress 可选，在每个目标完成处理后汇报真实累计进度。
	Progress func(ReuseProgress)
}

// ReuseProgress 汇报本地安装文件复用的真实累计进度。
type ReuseProgress struct {
	Path        string
	FilesDone   int
	FilesTotal  int
	CopiedBytes int64
	CachedBytes int64
}

// ReuseResult 汇总本地安装文件复用的最终结果。
type ReuseResult struct {
	// Matched 包含已在目标缓存中命中或已从源目录通过大小与 MD5 完整匹配并独立入库的目标条目。
	Matched []InstallTarget
	// Copied 是本次实际从源目录独立复制、完整校验并发布至目标 gamedl 缓存的对象（按内容对象去重）。
	Copied []gameres.Object
	// AlreadyCached 是目标 gamedl 缓存中原本已存在且有效、本次跳过复制且未覆盖的对象（按内容对象去重）。
	AlreadyCached []gameres.Object
	// Missing 是源目录中不存在的目标条目。
	Missing []InstallTarget
	// Mismatched 是源目录中存在但大小或 MD5 不匹配的目标条目（不会写入目标缓存）。
	Mismatched []Mismatch
	// CopiedBytes 是本次实际复制并发布到目标缓存的去重字节数。
	CopiedBytes int64
	// CachedBytes 是目标缓存中原本已有效存在的去重字节数。
	CachedBytes int64
}

type reuseRoots struct {
	source   *os.Root
	destWork *os.Root
}

func (r *reuseRoots) close() {
	if r.source != nil {
		_ = r.source.Close()
	}
	if r.destWork != nil {
		_ = r.destWork.Close()
	}
}

// ReuseLocalFiles 从只读国服源目录按目标清单路径、大小与 MD5 匹配文件，
// 独立复制（严禁硬链接与符号链接）至目标 gamedl 缓存，并经原有完整校验入库。
//
// 约束与语义：
//   - 对 SourceRoot 仅执行只读打开与属性/内容读取，绝不修改、创建或删除源目录内任何文件。
//   - 拒绝任意重解析点（符号链接、目录联接）、硬链接、UNC/相对路径及目录重叠。
//   - 目标缓存已存在有效 blob 时直接跳过且不覆盖；临时文件使用 O_EXCL 创建，失败立即清理。
//   - 源目录中缺失或大小/MD5 不匹配的文件分别记录在 Missing 与 Mismatched，不写入目标缓存。
//   - 复制期间若源文件句柄身份发生变化，立即删除临时文件并返回错误。
//   - 入库调用 gamedl.Engine.Publish 执行完整 MD5、大小与单链接复核并写入 cache/stamps.json。
func ReuseLocalFiles(ctx context.Context, in ReuseInput) (ReuseResult, error) {
	if err := ctx.Err(); err != nil {
		return ReuseResult{}, err
	}
	targets, err := reuseValidateInput(in)
	if err != nil {
		return ReuseResult{}, err
	}
	roots, err := reuseOpenRoots(in.SourceRoot, in.DestWorkRoot, in.TargetRoot)
	if err != nil {
		return ReuseResult{}, err
	}
	defer roots.close()

	res := ReuseResult{}
	if len(targets) == 0 {
		return res, nil
	}

	ledger := newTxnLedger()
	cachedSet := make(map[gameres.Object]bool)
	copiedSet := make(map[gameres.Object]bool)
	total := len(targets)
	emit := func(path string, done int) {
		if in.Progress != nil {
			in.Progress(ReuseProgress{
				Path:        path,
				FilesDone:   done,
				FilesTotal:  total,
				CopiedBytes: res.CopiedBytes,
				CachedBytes: res.CachedBytes,
			})
		}
	}

	for i, target := range targets {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		obj := gameres.Object{MD5: target.MD5, Size: target.Size}

		// 同内容对象在本次调用中已复制或已命中缓存时，不再重复读取或复制。
		if copiedSet[obj] || cachedSet[obj] {
			res.Matched = append(res.Matched, target)
			emit(target.Path, i+1)
			continue
		}

		// 先检查目标 gamedl 缓存：已有有效 blob 时绝不覆盖，也不再读取源文件。
		if _, _, err := in.DestEngine.VerifyBlobFast(ctx, obj, nil); err == nil {
			cachedSet[obj] = true
			res.AlreadyCached = append(res.AlreadyCached, obj)
			res.CachedBytes += obj.Size
			res.Matched = append(res.Matched, target)
			emit(target.Path, i+1)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			var te *gamedl.TaskError
			if !errors.As(err, &te) || te.Kind != gamedl.ErrChecksum {
				return res, reuseWrapEngineErr(err)
			}
			// 既有缓存 blob 已损坏（ErrChecksum）：仅在源目录提供通过完整校验的副本后才由 Publish 原子替换。
		}

		outcome, mismatchReason, err := reuseCopyOne(ctx, roots, in.DestEngine, target, obj, ledger)
		if err != nil {
			return res, err
		}
		switch outcome {
		case reuseOutcomeMissing:
			res.Missing = append(res.Missing, target)
		case reuseOutcomeMismatch:
			res.Mismatched = append(res.Mismatched, Mismatch{Path: target.Path, Reason: mismatchReason})
		case reuseOutcomeCopied:
			copiedSet[obj] = true
			res.Copied = append(res.Copied, obj)
			res.CopiedBytes += obj.Size
			res.Matched = append(res.Matched, target)
		}
		emit(target.Path, i+1)
	}
	return res, nil
}

type reuseOutcome uint8

const (
	reuseOutcomeCopied reuseOutcome = iota + 1
	reuseOutcomeMissing
	reuseOutcomeMismatch
)

func reuseValidateInput(in ReuseInput) ([]InstallTarget, error) {
	if in.SourceRoot == "" || in.DestWorkRoot == "" || in.DestEngine == nil {
		return nil, ErrInvalidState
	}
	seen := make(map[string]InstallTarget, len(in.Targets))
	out := make([]InstallTarget, 0, len(in.Targets))
	for _, t := range in.Targets {
		if err := txnTargetValid(t); err != nil {
			return nil, err
		}
		key := strings.ToUpper(t.Path)
		if prev, exists := seen[key]; exists {
			if prev.MD5 != t.MD5 || prev.Size != t.Size {
				return nil, ErrInvalidState
			}
			continue
		}
		seen[key] = t
		out = append(out, t)
	}
	return out, nil
}

// reusePathsOverlap 按 Windows 大写序语义判断两个路径是否相同或存在包含关系。
func reusePathsOverlap(a, b string) bool {
	return txnPathsOverlap(strings.ToUpper(filepath.Clean(a)), strings.ToUpper(filepath.Clean(b)))
}

// reuseResolveSafePath 校验绝对本地盘符路径所有已存在前缀均非重解析点且为目录，
// 并返回基于已打开句柄解析出的卷 GUID 规范路径（保留尚不存在的尾部段）。
func reuseResolveSafePath(name string) (string, error) {
	if !filepath.IsAbs(name) {
		return "", ErrUnsafeTarget
	}
	clean := filepath.Clean(name)
	volume := filepath.VolumeName(clean)
	if len(volume) != 2 || strings.HasPrefix(clean, `\\`) {
		return "", ErrUnsafeTarget
	}
	current := volume + string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(clean, current), string(filepath.Separator))
	existing := current
	var missing []string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if len(missing) > 0 {
			missing = append(missing, part)
			continue
		}
		next := filepath.Join(current, part)
		st, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, part)
			continue
		}
		if err != nil {
			return "", err
		}
		if txnReparse(st) || !st.IsDir() {
			return "", ErrUnsafeTarget
		}
		current = next
		existing = next
	}
	root, err := os.OpenRoot(existing)
	if err != nil {
		return "", err
	}
	defer root.Close()
	guid, err := txnGUIDRootPath(root)
	if err != nil {
		return "", err
	}
	if len(missing) == 0 {
		return guid, nil
	}
	return filepath.Join(append([]string{guid}, missing...)...), nil
}

func reuseOpenRoots(sourceRoot, destWorkRoot, targetRoot string) (*reuseRoots, error) {
	if err := txnAbsoluteSafe(sourceRoot); err != nil {
		return nil, err
	}
	if err := txnAbsoluteSafe(destWorkRoot); err != nil {
		return nil, err
	}
	if reusePathsOverlap(sourceRoot, destWorkRoot) {
		return nil, ErrUnsafeTarget
	}
	drivePtr, err := windows.UTF16PtrFromString(filepath.VolumeName(filepath.Clean(sourceRoot)) + `\`)
	if err != nil {
		return nil, err
	}
	if kind := windows.GetDriveType(drivePtr); kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
		return nil, ErrUnsafeTarget
	}

	src, err := os.OpenRoot(sourceRoot)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*reuseRoots, error) {
		_ = src.Close()
		return nil, err
	}
	destWork, err := os.OpenRoot(destWorkRoot)
	if err != nil {
		return fail(err)
	}
	failBoth := func(err error) (*reuseRoots, error) {
		_ = destWork.Close()
		return fail(err)
	}

	// 基于真实打开句柄的卷 GUID 路径复核，防范驱动器别名、大小写差异与目录联接绕过。
	srcGUID, se := txnGUIDRootPath(src)
	workGUID, we := txnGUIDRootPath(destWork)
	if se != nil || we != nil {
		return failBoth(errors.Join(ErrUnsafeTarget, se, we))
	}
	if reusePathsOverlap(srcGUID, workGUID) {
		return failBoth(ErrUnsafeTarget)
	}

	if targetRoot != "" {
		if reusePathsOverlap(sourceRoot, targetRoot) {
			return failBoth(ErrUnsafeTarget)
		}
		targetGUID, err := reuseResolveSafePath(targetRoot)
		if err != nil {
			return failBoth(err)
		}
		if reusePathsOverlap(srcGUID, targetGUID) {
			return failBoth(ErrUnsafeTarget)
		}
	}

	// 要求目标 gamedl 缓存目录结构已存在且不含重解析点。
	for _, dir := range []string{"cache", "cache/tmp", "cache/blobs"} {
		if err := txnSafe(destWork, dir, false); err != nil {
			return failBoth(err)
		}
		st, err := destWork.Lstat(dir)
		if err != nil {
			return failBoth(err)
		}
		if txnReparse(st) || !st.IsDir() {
			return failBoth(ErrUnsafeTarget)
		}
	}
	return &reuseRoots{source: src, destWork: destWork}, nil
}

func reuseCopyOne(
	ctx context.Context,
	roots *reuseRoots,
	engine *gamedl.Engine,
	target InstallTarget,
	obj gameres.Object,
	ledger *txnLedger,
) (reuseOutcome, string, error) {
	if err := txnSafeLedger(roots.source, target.Path, true, ledger); err != nil {
		return 0, "", err
	}
	src, err := roots.source.Open(target.Path)
	if errors.Is(err, os.ErrNotExist) {
		return reuseOutcomeMissing, "", nil
	}
	if err != nil {
		return 0, "", err
	}
	defer src.Close()

	before, err := txnHandleStamp(src)
	if err != nil {
		return 0, "", err
	}
	if before.Size != target.Size {
		return reuseOutcomeMismatch, "size", nil
	}

	tmpRel := "cache/tmp/reuse-" + rand.Text() + ".part"
	if err := txnSafeLedger(roots.destWork, tmpRel, true, ledger); err != nil {
		return 0, "", err
	}
	dst, err := roots.destWork.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, "", err
	}
	closed := false
	published := false
	defer func() {
		if !closed {
			_ = dst.Close()
		}
		if !published {
			_ = roots.destWork.Remove(tmpRel)
		}
	}()

	reader := io.LimitReader(src, target.Size+1)
	h := md5.New()
	ptr := txnBufPool.Get().(*[]byte)
	buf := *ptr
	defer txnBufPool.Put(ptr)

	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		n, rerr := reader.Read(buf)
		if n > 0 {
			w, werr := dst.Write(buf[:n])
			if werr != nil {
				return 0, "", werr
			}
			if w != n {
				return 0, "", io.ErrShortWrite
			}
			h.Write(buf[:n])
			written += int64(n)
			if hook := reuseReadHook; hook != nil {
				hook(target.Path, written)
			}
			if err := ctx.Err(); err != nil {
				return 0, "", err
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return 0, "", rerr
		}
	}

	after, err := txnHandleStamp(src)
	if err != nil {
		return 0, "", err
	}
	if after != before {
		return 0, "", fmt.Errorf("source changed during copy: %s", target.Path)
	}
	if written != target.Size {
		return reuseOutcomeMismatch, "size", nil
	}
	if hex.EncodeToString(h.Sum(nil)) != target.MD5 {
		return reuseOutcomeMismatch, "md5", nil
	}
	if err := dst.Sync(); err != nil {
		return 0, "", err
	}
	closed = true
	if err := dst.Close(); err != nil {
		return 0, "", err
	}

	// 复核临时文件安全属性与单链接约束后，交由 gamedl.Engine.Publish 执行完整校验与原子入库。
	tmpStamp, err := txnStatStampLedger(roots.destWork, tmpRel, ledger)
	if err != nil {
		return 0, "", err
	}
	if tmpStamp.Size != target.Size {
		return 0, "", fmt.Errorf("staged copy size mismatch: %s", target.Path)
	}
	if err := engine.Publish(ctx, obj, tmpRel); err != nil {
		return 0, "", reuseWrapEngineErr(err)
	}
	published = true
	return reuseOutcomeCopied, "", nil
}

func reuseWrapEngineErr(err error) error {
	var te *gamedl.TaskError
	if errors.As(err, &te) && te.Kind == gamedl.ErrPathUnsafe {
		return fmt.Errorf("%w: %w", ErrUnsafeTarget, err)
	}
	return err
}
