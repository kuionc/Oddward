// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameres"
	"golang.org/x/sys/windows"
)

const worldWork = ".oddward-world"
const worldWorkspace = worldWork + "/v1"

// WorldRoots 持有经路径和卷 GUID 核对的源、目标目录。
type WorldRoots struct {
	source, target         *os.Root
	sourceGUID, targetGUID string
}

// OpenWorldRoots 只读验证目录隔离。目标必须是空目录或尚未发布的国际服工作目录。
func OpenWorldRoots(source, target string) (*WorldRoots, error) {
	if err := worldDirectory(target); err != nil {
		return nil, err
	}
	r := &WorldRoots{}
	var err error
	r.target, err = os.OpenRoot(target)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*WorldRoots, error) {
		r.Close()
		return nil, err
	}
	r.targetGUID, err = txnGUIDRootPath(r.target)
	if err != nil {
		return fail(err)
	}
	if source != "" {
		if err := worldDirectory(source); err != nil {
			return fail(err)
		}
		r.source, err = os.OpenRoot(source)
		if err != nil {
			return fail(err)
		}
		r.sourceGUID, err = txnGUIDRootPath(r.source)
		if err != nil {
			return fail(err)
		}
		if reusePathsOverlap(r.sourceGUID, r.targetGUID) || reusePathsOverlap(source, target) {
			return fail(ErrUnsafeTarget)
		}
	}
	if err := r.checkTarget(); err != nil {
		return fail(err)
	}
	return r, nil
}

func (r *WorldRoots) Close() {
	if r.source != nil {
		_ = r.source.Close()
	}
	_ = r.target.Close()
}

func worldDirectory(name string) error {
	if name != filepath.Clean(name) || filepath.Dir(name) == name {
		return ErrUnsafeTarget
	}
	if err := txnAbsoluteSafe(name); err != nil {
		return err
	}
	drive, err := windows.UTF16PtrFromString(filepath.VolumeName(name) + string(filepath.Separator))
	if err != nil {
		return err
	}
	kind := windows.GetDriveType(drive)
	if kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
		return ErrUnsafeTarget
	}
	return nil
}

func (r *WorldRoots) checkTarget() error {
	if err := worldOnlyDirectory(r.target, ".", worldWork); err != nil {
		return err
	}
	return worldOnlyDirectory(r.target, worldWork, "v1")
}

func worldOnlyDirectory(root *os.Root, parent, allowed string) error {
	f, err := root.Open(parent)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	entries, err := f.ReadDir(2)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	for _, e := range entries {
		if e.Name() != allowed {
			return ErrTargetExists
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() || txnReparse(info) {
			return ErrUnsafeTarget
		}
	}
	return nil
}

// LocalObjects 对同路径、同大小的源文件做完整核对，按内容身份返回复用估量。
func (r *WorldRoots) LocalObjects(ctx context.Context, targets []gameres.Target) (map[gameres.Object]bool, error) {
	available := make(map[gameres.Object]bool)
	if r.source == nil {
		return available, ctx.Err()
	}
	ledger := newTxnLedger()
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		want := worldTarget(t)
		if err := txnTargetValid(want); err != nil {
			return nil, err
		}
		obj := worldObject(t)
		if available[obj] {
			continue
		}
		stamp, err := txnStatStampLedger(r.source, want.Path, ledger)
		if errors.Is(err, os.ErrNotExist) || (err == nil && stamp.Size != want.Size) {
			continue
		}
		if err != nil {
			return nil, err
		}
		actual, _, err := txnIdentityLedger(ctx, r.source, want.Path, ledger, nil)
		if err != nil {
			return nil, err
		}
		if actual == want {
			available[obj] = true
		}
	}
	return available, nil
}

func worldTarget(t gameres.Target) InstallTarget {
	return InstallTarget{Path: t.Path, MD5: t.MD5, Size: t.Size}
}

func worldObject(t gameres.Target) gameres.Object {
	return gameres.Object{MD5: t.MD5, Size: t.Size}
}

// Identities 返回用于将预览绑定到源目录和目标目录的卷 GUID 路径。
func (r *WorldRoots) Identities() (string, string) {
	return strings.ToUpper(r.sourceGUID), strings.ToUpper(r.targetGUID)
}

func (r *WorldRoots) TargetPath() string { return r.target.Name() }

// Prepare 在通过预览确认后创建独立的工作目录。
func (r *WorldRoots) Prepare() (string, error) {
	if err := r.checkTarget(); err != nil {
		return "", err
	}
	if err := r.target.MkdirAll(worldWorkspace, 0700); err != nil {
		return "", err
	}
	if err := txnSafe(r.target, worldWorkspace, false); err != nil {
		return "", err
	}
	return filepath.Join(r.TargetPath(), filepath.FromSlash(worldWorkspace)), nil
}

// CopyLocal 将仍匹配的国服文件独立复制到国际服下载缓存。
func (r *WorldRoots) CopyLocal(ctx context.Context, work string, engine *gamedl.Engine, targets []gameres.Target, eligible map[gameres.Object]bool) (map[gameres.Object]bool, error) {
	candidates := make([]InstallTarget, 0, len(targets))
	for _, t := range targets {
		if eligible[worldObject(t)] {
			candidates = append(candidates, worldTarget(t))
		}
	}
	result, err := ReuseLocalFiles(ctx, ReuseInput{
		SourceRoot: r.source.Name(), TargetRoot: r.TargetPath(), DestWorkRoot: work,
		DestEngine: engine, Targets: candidates,
	})
	if err != nil {
		return nil, err
	}
	copied := make(map[gameres.Object]bool, len(result.Matched))
	for _, match := range result.Matched {
		copied[gameres.Object{MD5: match.MD5, Size: match.Size}] = true
	}
	return copied, nil
}

// StageAndPublish 在同卷写入并校验独立文件，最后一次重命名发布完整资源树。
func (r *WorldRoots) StageAndPublish(ctx context.Context, generation string, engine *gamedl.Engine, targets []gameres.Target, inputs map[gameres.Object]gameres.Source, progress func(int64, int64)) error {
	if !stateValidMD5(generation) || len(targets) == 0 {
		return ErrInvalidState
	}
	stage := worldWorkspace + "/stage-" + generation
	if err := txnSafe(r.target, stage, true); err != nil {
		return err
	}
	if err := r.target.MkdirAll(stage, 0700); err != nil {
		return err
	}
	expected := make(map[string]bool, len(targets))
	blobs := make(map[gameres.Object]string)
	var total, done int64
	for _, t := range targets {
		if err := txnTargetValid(worldTarget(t)); err != nil {
			return err
		}
		total += t.Size
		expected[strings.ToUpper(t.Path)] = true
	}
	if progress != nil {
		progress(0, total)
	}
	for _, t := range targets {
		want := worldTarget(t)
		input, ok := inputs[worldObject(t)]
		if !ok {
			return ErrInvalidState
		}
		blob := blobs[input.Object]
		if blob == "" {
			path, err := engine.BlobPath(input.Object)
			if err != nil {
				return err
			}
			blob = worldWorkspace + "/" + path
			blobs[input.Object] = blob
		}
		if err := r.stageFile(ctx, stage, blob, want, input.Offset); err != nil {
			return err
		}
		done += want.Size
		if progress != nil {
			progress(done, total)
		}
	}
	if err := fs.WalkDir(r.target.FS(), stage+"/Client", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if txnReparse(info) {
			return ErrUnsafeTarget
		}
		if !info.IsDir() {
			key := strings.ToUpper(strings.TrimPrefix(name, stage+"/"))
			if !expected[key] || !info.Mode().IsRegular() {
				return ErrTargetExists
			}
			delete(expected, key)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(expected) != 0 {
		return ErrInvalidState
	}
	if err := r.checkTarget(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.publish(stage + "/Client"); err != nil {
		return err
	}
	for _, blob := range blobs {
		if txnSafe(r.target, blob, false) == nil {
			_ = r.target.Remove(blob)
		}
	}
	_ = r.target.Remove(stage)
	return nil
}

func (r *WorldRoots) stageFile(ctx context.Context, stage, blob string, want InstallTarget, offset int64) error {
	dest := stage + "/" + want.Path
	if err := txnSafe(r.target, dest, true); err != nil {
		return err
	}
	if actual, err := txnIdentity(ctx, r.target, dest); err == nil {
		if actual.MD5 == want.MD5 && actual.Size == want.Size {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrRecoveryRequired, want.Path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := txnSafe(r.target, blob, false); err != nil {
		return err
	}
	from, err := r.target.Open(blob)
	if err != nil {
		return err
	}
	defer from.Close()
	before, err := txnHandleStamp(from)
	if err != nil {
		return err
	}
	if offset < 0 || offset > before.Size-want.Size {
		return ErrInvalidState
	}
	parent := path.Dir(dest)
	if err := r.target.MkdirAll(parent, 0700); err != nil {
		return err
	}
	tmp := stage + "/part-" + rand.Text()
	to, err := r.target.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer r.target.Remove(tmp)
	defer to.Close()
	h := md5.New()
	reader := io.NewSectionReader(from, offset, want.Size)
	buffer := txnBufPool.Get().(*[]byte)
	defer txnBufPool.Put(buffer)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := reader.Read(*buffer)
		if n > 0 {
			if _, err := to.Write((*buffer)[:n]); err != nil {
				return err
			}
			h.Write((*buffer)[:n])
			written += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	after, err := txnHandleStamp(from)
	if err != nil {
		return err
	}
	if written != want.Size || before != after || fmt.Sprintf("%x", h.Sum(nil)) != want.MD5 {
		return fmt.Errorf("国际服暂存文件校验失败：%s", want.Path)
	}
	if err := to.Sync(); err != nil {
		return err
	}
	if err := to.Close(); err != nil {
		return err
	}
	if err := txnSafe(r.target, parent, false); err != nil {
		return err
	}
	return r.moveNoReplace(tmp, dest)
}

func (r *WorldRoots) publish(from string) error {
	if err := txnSafe(r.target, from, false); err != nil {
		return err
	}
	return r.moveNoReplace(from, "Client")
}

func (r *WorldRoots) moveNoReplace(from, to string) error {
	dir, err := txnGUIDRootPath(r.target)
	if err != nil {
		return err
	}
	if !strings.EqualFold(dir, r.targetGUID) {
		return ErrUnsafeTarget
	}
	oldName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(from)))
	if err != nil {
		return err
	}
	newName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(to)))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(oldName, newName, windows.MOVEFILE_WRITE_THROUGH)
}
