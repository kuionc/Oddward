// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

const (
	voiceTxnPreparing   = "preparing"
	voiceTxnApplying    = "applying"
	voiceTxnVerifying   = "verifying"
	voiceTxnDone        = "done"
	voiceTxnRollingBack = "rolling_back"
	voiceTxnRolledBack  = "rolled_back"
	voiceTxnFailed      = "failed"
)

type voiceTxnEntry struct {
	Path       string `json:"path"`
	TargetMD5  string `json:"targetMD5"`
	TargetSize int64  `json:"targetSize"`
	Existed    bool   `json:"existed"`
	BackupName string `json:"backupName,omitempty"`
	PrevMD5    string `json:"prevMD5,omitempty"`
	PrevSize   int64  `json:"prevSize,omitempty"`
	Applied    bool   `json:"applied"`
}

type voiceTxnRecord struct {
	TxnID        string
	InstallKey   string
	Kind         string
	Language     string
	Layout       string
	Phase        string
	BackupDir    string
	SettingsPath string
	Entries      []voiceTxnEntry
	Err          string
	CreatedAt    int64
	UpdatedAt    int64
}

type voiceInstallRow struct {
	InstallKey    string
	Language      string
	Branch        string
	Version       string
	ListHash      string
	CatalogDigest string
	State         string
	FilesJSON     string
	TotalBytes    int64
	UpdatedAt     int64
}

func newVoiceTxnID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "vp-" + hex.EncodeToString(b[:])
}

func (b *VoicePackBackend) saveVoiceTxn(ctx context.Context, rec voiceTxnRecord) error {
	if b.DB == nil {
		return errors.New("语音包数据库不可用")
	}
	entriesBytes, err := json.Marshal(rec.Entries)
	if err != nil {
		return err
	}
	now := time.Now().UTC().UnixNano()
	if rec.CreatedAt == 0 {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	return b.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO voicepack_txns(txn_id, install_key, kind, language, layout, phase, backup_dir, settings_path, entries_json, err, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(txn_id) DO UPDATE SET
	layout = excluded.layout,
	phase = excluded.phase,
	backup_dir = excluded.backup_dir,
	settings_path = excluded.settings_path,
	entries_json = excluded.entries_json,
	err = excluded.err,
	updated_at = excluded.updated_at`,
			rec.TxnID, rec.InstallKey, rec.Kind, rec.Language, rec.Layout, rec.Phase,
			rec.BackupDir, rec.SettingsPath, string(entriesBytes), rec.Err,
			rec.CreatedAt, rec.UpdatedAt,
		)
		return err
	})
}

func (b *VoicePackBackend) saveVoiceInstall(ctx context.Context, row voiceInstallRow) error {
	if b.DB == nil {
		return nil
	}
	row.UpdatedAt = time.Now().UTC().UnixNano()
	return b.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO voicepack_installs(install_key, language, branch, version, list_hash, catalog_digest, state, files_json, total_bytes, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(install_key, language) DO UPDATE SET
	branch = excluded.branch,
	version = excluded.version,
	list_hash = excluded.list_hash,
	catalog_digest = excluded.catalog_digest,
	state = excluded.state,
	files_json = excluded.files_json,
	total_bytes = excluded.total_bytes,
	updated_at = excluded.updated_at`,
			row.InstallKey, row.Language, row.Branch, row.Version, row.ListHash,
			row.CatalogDigest, row.State, row.FilesJSON, row.TotalBytes, row.UpdatedAt,
		)
		return err
	})
}

func (b *VoicePackBackend) listUnfinishedVoiceTxns(ctx context.Context, installKey string) ([]voiceTxnRecord, error) {
	if b.DB == nil {
		return nil, nil
	}
	rows, err := b.DB.Query(ctx, `
SELECT txn_id, install_key, kind, language, layout, phase, backup_dir, settings_path, entries_json, err, created_at, updated_at
FROM voicepack_txns
WHERE install_key = ? AND phase NOT IN ('done', 'rolled_back')
ORDER BY created_at DESC`, installKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []voiceTxnRecord
	for rows.Next() {
		var r voiceTxnRecord
		var entriesJSON string
		if err := rows.Scan(&r.TxnID, &r.InstallKey, &r.Kind, &r.Language, &r.Layout, &r.Phase, &r.BackupDir, &r.SettingsPath, &entriesJSON, &r.Err, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if entriesJSON != "" {
			if err := json.Unmarshal([]byte(entriesJSON), &r.Entries); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func pendingRecoveryError(pending []voiceTxnRecord, fallback string) error {
	for _, rec := range pending {
		if rec.Phase == voiceTxnFailed && rec.Err != "" {
			return fmt.Errorf("%w: %s", voicepack.ErrRecoveryRequired, rec.Err)
		}
	}
	return fmt.Errorf("%w: %s", voicepack.ErrRecoveryRequired, fallback)
}

// pendingVoiceTxnError 只读检查是否存在未完成事务，绝不获取锁或修改任何文件、设置与数据库行。
func (b *VoicePackBackend) pendingVoiceTxnError(ctx context.Context, installKey string) error {
	pending, err := b.listUnfinishedVoiceTxns(ctx, installKey)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	return pendingRecoveryError(pending, "检测到未完成的语音包事务，请稍后重试恢复")
}

// tryRecoverPendingVoiceTxns 仅在检测到未完成事务时以非阻塞方式尝试获取双锁后恢复；
// 任一锁被占用时绝不写入文件、设置或事务状态，仅返回待恢复错误。
func (b *VoicePackBackend) tryRecoverPendingVoiceTxns(ctx context.Context, root, installKey string) error {
	pending, err := b.listUnfinishedVoiceTxns(ctx, installKey)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	// 若已有不可自动恢复的失败记录，直接报告而不争抢锁或写入。
	for _, rec := range pending {
		if rec.Phase == voiceTxnFailed {
			return pendingRecoveryError(pending, "存在无法自动恢复的语音包事务")
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exclusion, err := acquireDownloadMutation(root)
	if err != nil {
		return pendingRecoveryError(pending, "检测到未完成的语音包事务，但当前无法获取互斥锁，请稍后重试")
	}
	defer exclusion.Close()

	lease, err := acquireDownloadWork(root)
	if err != nil {
		return pendingRecoveryError(pending, "检测到未完成的语音包事务，但当前无法获取工作目录锁，请稍后重试")
	}
	defer lease.Close()

	return b.recoverPendingVoiceTxnsLocked(ctx, root, installKey)
}

// recoverPendingVoiceTxnsLocked 在游戏未运行时自动回滚未完成的语音包提交或设置切换事务。
// 调用方必须已同时持有 acquireDownloadMutation 与 acquireDownloadWork 双锁；本函数不会重复取锁以免自锁。
// 若存在无法安全自动回滚的记录，返回错误以失败关闭并阻止后续写入。
func (b *VoicePackBackend) recoverPendingVoiceTxnsLocked(ctx context.Context, root, installKey string) error {
	pending, err := b.listUnfinishedVoiceTxns(ctx, installKey)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	for _, rec := range pending {
		if rec.Phase == voiceTxnFailed {
			return fmt.Errorf("%w: %s", voicepack.ErrRecoveryRequired, rec.Err)
		}
		if err := b.guard(ctx, true); err != nil {
			return fmt.Errorf("%w: 请先退出游戏以完成中断事务回滚", voicepack.ErrRecoveryRequired)
		}
		rec.Phase = voiceTxnRollingBack
		if err := b.saveVoiceTxn(ctx, rec); err != nil {
			return err
		}
		var rerr error
		switch rec.Kind {
		case "commit":
			rerr = rollbackCommitTxn(root, rec)
		case "switch":
			bakPath := filepath.Join(rec.BackupDir, "GameUserSettings.ini.bak")
			rerr = restoreSettingsFromBackup(rec.SettingsPath, bakPath)
		default:
			rerr = errors.New("未知事务类型")
		}
		if rerr != nil {
			rec.Phase = voiceTxnFailed
			rec.Err = rerr.Error()
			_ = b.saveVoiceTxn(context.WithoutCancel(ctx), rec)
			return fmt.Errorf("%w: %v", voicepack.ErrRecoveryRequired, rerr)
		}
		rec.Phase = voiceTxnRolledBack
		rec.Err = ""
		if err := b.saveVoiceTxn(context.WithoutCancel(ctx), rec); err != nil {
			return err
		}
		if rec.BackupDir != "" {
			_ = os.RemoveAll(rec.BackupDir)
		}
	}
	return nil
}

// rollbackCommitTxn 逆序回滚一次语音文件提交事务：
// 已存在文件用备份原子恢复；本次新建文件仅在大小和 MD5 匹配本次目标时才删除，避免误删用户手动放入的文件。
// 恢复目标固定为事务开始时记录的布局，绝不按当前激活画质重新探测。
func rollbackCommitTxn(root string, rec voiceTxnRecord) error {
	if !gamelayout.ValidDir(rec.Layout) {
		return fmt.Errorf("%w: invalid voicepack transaction layout %q", voicepack.ErrRecoveryRequired, rec.Layout)
	}
	resourceRoot := gamelayout.Dir(root, rec.Layout)
	if _, err := downloadDirectory(resourceRoot, false); err != nil {
		return err
	}
	installRoot, err := os.OpenRoot(resourceRoot)
	if err != nil {
		return err
	}
	defer installRoot.Close()

	var firstErr error
	for i := len(rec.Entries) - 1; i >= 0; i-- {
		e := rec.Entries[i]
		if !e.Applied {
			continue
		}
		rel := strings.TrimLeft(strings.ReplaceAll(e.Path, `\`, "/"), "/")
		if err := validateVoiceInstallRelPath(rel); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if e.Existed {
			if e.BackupName == "" || rec.BackupDir == "" {
				if firstErr == nil {
					firstErr = fmt.Errorf("缺少文件备份：%s", rel)
				}
				continue
			}
			bakPath := filepath.Join(rec.BackupDir, e.BackupName)
			if err := ensureParentDirsSafe(installRoot, rel); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			destFull := filepath.Join(resourceRoot, filepath.FromSlash(rel))
			if err := copyFileAtomicVerify(bakPath, destFull, e.PrevSize, e.PrevMD5); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("恢复 %s 失败：%w", rel, err)
				}
			}
			continue
		}
		// 本次新建的文件：仅在磁盘内容仍匹配 targetMD5 + targetSize 时删除。
		curSize, curMD5, exists, serr := statAndHashRel(installRoot, rel)
		if serr != nil {
			if firstErr == nil {
				firstErr = serr
			}
			continue
		}
		if !exists {
			continue
		}
		if curSize == e.TargetSize && strings.EqualFold(curMD5, e.TargetMD5) {
			if rerr := installRoot.Remove(rel); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				if firstErr == nil {
					firstErr = rerr
				}
			}
		}
	}
	return firstErr
}

func validateVoiceInstallRelPath(rel string) error {
	prefix := strings.ToUpper(voicepack.ContentPrefix + "TagPatchPaks/")
	norm, err := gameres.NormalizePath(rel)
	if err != nil || !strings.HasPrefix(strings.ToUpper(norm), prefix) {
		return voicepack.ErrPathUnsafe
	}
	return nil
}

func ensureParentDirsSafe(root *os.Root, rel string) error {
	dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	if dir == "." || dir == "" {
		return nil
	}
	var cur string
	for part := range strings.SplitSeq(dir, "/") {
		if part == "" {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur += "/" + part
		}
		if err := root.Mkdir(cur, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, err := root.Lstat(cur)
		if err != nil {
			return err
		}
		if !fi.IsDir() || downloadReparse(fi) {
			return voicepack.ErrPathUnsafe
		}
	}
	return nil
}

func statAndHashRel(root *os.Root, rel string) (size int64, digest string, exists bool, err error) {
	info, err := root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, "", false, nil
		}
		return 0, "", false, err
	}
	if !info.Mode().IsRegular() || downloadReparse(info) {
		return 0, "", false, voicepack.ErrPathUnsafe
	}
	f, err := root.Open(rel)
	if err != nil {
		return 0, "", false, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return 0, "", false, err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return 0, "", false, voicepack.ErrPathUnsafe
	}
	h := md5.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", false, err
	}
	return n, hex.EncodeToString(h.Sum(nil)), true, nil
}

func copyFileWithVerify(srcPath, dstPath string, wantSize int64, wantMD5 string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || downloadReparse(info) {
		return voicepack.ErrPathUnsafe
	}
	if wantSize >= 0 && info.Size() != wantSize {
		return errors.New("源文件大小不匹配")
	}
	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(dstPath)
		}
	}()
	h := md5.New()
	n, copyErr := io.Copy(io.MultiWriter(dst, h), src)
	if copyErr == nil {
		copyErr = dst.Sync()
	}
	if err := errors.Join(copyErr, dst.Close()); err != nil {
		return err
	}
	if wantSize >= 0 && n != wantSize {
		return errors.New("拷贝大小不匹配")
	}
	if wantMD5 != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), wantMD5) {
		return errors.New("拷贝校验和不一致")
	}
	cleanup = false
	return nil
}

func copyFileAtomicVerify(srcPath, dstPath string, wantSize int64, wantMD5 string) error {
	tmp := filepath.Join(filepath.Dir(dstPath), ".oddward-vp-"+rand.Text()+".tmp")
	if err := copyFileWithVerify(srcPath, tmp, wantSize, wantMD5); err != nil {
		return err
	}
	if err := atomicReplaceFile(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// copyBlobAtomicToInstall 将已校验的 blob 原子写入游戏目录目标路径，写入过程中再次验证大小和 MD5。
func copyBlobAtomicToInstall(blobAbsPath, destAbsPath string, wantSize int64, wantMD5 string) error {
	return copyFileAtomicVerify(blobAbsPath, destAbsPath, wantSize, wantMD5)
}

func encodeDBInstalledFiles(specs []voicepack.FileSpec) string {
	type item struct {
		Path string `json:"path"`
		MD5  string `json:"md5"`
		Size int64  `json:"size"`
	}
	items := make([]item, 0, len(specs))
	for _, s := range specs {
		items = append(items, item{Path: s.Path, MD5: s.MD5, Size: s.Size})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// ensureDB 保证测试或调用方缺少数据库时给出明确错误。
func ensureVoiceDB(db *database.DB) error {
	if db == nil {
		return errors.New("语音包数据库不可用")
	}
	return nil
}
