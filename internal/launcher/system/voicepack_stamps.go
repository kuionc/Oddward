// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/nerv-base/Oddward/internal/voicepack"
	"golang.org/x/sys/windows"
)

const (
	voiceStampSchema      = 1
	voiceStampMetaPrefix  = "voicepack.stamps."
	voiceStampMaxBytes    = 4 << 20
	voiceStampMaxEntries  = 4096
	voiceStampSampleBytes = 4096
)

// errVoiceStampSkip 表示文件不符合安全指纹缓存条件（例如硬链接或读取期间元数据变化），应回退完整 MD5。
var errVoiceStampSkip = errors.New("skip voice file stamp")

// voiceFileStamp 将已完成完整 MD5 校验的语音文件绑定到 NTFS 句柄身份、单链接约束与首尾各 4 KiB 抽样摘要。
// 任意大小、修改时间、FileID、硬链接数或首尾内容变化都会导致未命中并回退完整 MD5。
type voiceFileStamp struct {
	MD5          string `json:"md5"`
	Size         int64  `json:"size"`
	VolumeSerial uint32 `json:"volumeSerial"`
	IndexHigh    uint32 `json:"indexHigh"`
	IndexLow     uint32 `json:"indexLow"`
	MtimeUnix    int64  `json:"mtimeUnix"`
	SampleMD5    string `json:"sampleMD5"`
}

type voiceStampDoc struct {
	Schema  int                       `json:"schema"`
	Entries map[string]voiceFileStamp `json:"entries"`
}

func (s voiceFileStamp) valid() bool {
	return s.Size >= 0 && isLowerMD5Hex(s.MD5) && isLowerMD5Hex(s.SampleMD5) &&
		(s.VolumeSerial != 0 || s.IndexHigh != 0 || s.IndexLow != 0)
}

func (s voiceFileStamp) sameHandleAndSample(live voiceFileStamp) bool {
	return s.Size == live.Size &&
		s.VolumeSerial == live.VolumeSerial &&
		s.IndexHigh == live.IndexHigh &&
		s.IndexLow == live.IndexLow &&
		s.MtimeUnix == live.MtimeUnix &&
		s.SampleMD5 == live.SampleMD5
}

func isLowerMD5Hex(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func readVoiceAtFull(f *os.File, buf []byte, off int64) error {
	for len(buf) > 0 {
		n, err := f.ReadAt(buf, off)
		buf = buf[n:]
		off += int64(n)
		if err != nil {
			if errors.Is(err, io.EOF) && len(buf) == 0 {
				return nil
			}
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}

func voiceHandleInfo(f *os.File) (windows.ByHandleFileInformation, int64, error) {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return info, 0, errVoiceStampSkip
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return info, 0, voicepack.ErrPathUnsafe
	}
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return info, 0, voicepack.ErrPathUnsafe
	}
	if info.NumberOfLinks != 1 {
		return info, 0, errVoiceStampSkip
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size < 0 {
		return info, 0, errVoiceStampSkip
	}
	return info, size, nil
}

// computeVoiceFileStamp 在不读取整文件的前提下获取 NTFS 句柄信息与首尾各 4 KiB 抽样摘要。
func computeVoiceFileStamp(f *os.File) (voiceFileStamp, error) {
	before, size, err := voiceHandleInfo(f)
	if err != nil {
		return voiceFileStamp{}, err
	}
	h := md5.New()
	if size > 0 {
		var buf [voiceStampSampleBytes]byte
		headLen := min(int64(voiceStampSampleBytes), size)
		if err := readVoiceAtFull(f, buf[:headLen], 0); err != nil {
			return voiceFileStamp{}, errVoiceStampSkip
		}
		h.Write(buf[:headLen])
		if size > voiceStampSampleBytes {
			tailStart := max(int64(voiceStampSampleBytes), size-voiceStampSampleBytes)
			tailLen := size - tailStart
			if err := readVoiceAtFull(f, buf[:tailLen], tailStart); err != nil {
				return voiceFileStamp{}, errVoiceStampSkip
			}
			h.Write(buf[:tailLen])
		}
	}
	after, afterSize, err := voiceHandleInfo(f)
	if err != nil {
		return voiceFileStamp{}, err
	}
	if size != afterSize ||
		before.VolumeSerialNumber != after.VolumeSerialNumber ||
		before.FileIndexHigh != after.FileIndexHigh ||
		before.FileIndexLow != after.FileIndexLow ||
		before.LastWriteTime != after.LastWriteTime {
		return voiceFileStamp{}, errVoiceStampSkip
	}
	return voiceFileStamp{
		Size:         size,
		VolumeSerial: before.VolumeSerialNumber,
		IndexHigh:    before.FileIndexHigh,
		IndexLow:     before.FileIndexLow,
		MtimeUnix:    before.LastWriteTime.Nanoseconds(),
		SampleMD5:    hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func voiceStampMetaKey(installKey string) string {
	return voiceStampMetaPrefix + installKey
}

func (b *VoicePackBackend) loadVoiceStamps(ctx context.Context, installKey string) map[string]voiceFileStamp {
	out := make(map[string]voiceFileStamp)
	if b.DB == nil || installKey == "" {
		return out
	}
	var raw string
	err := b.DB.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = ?`, voiceStampMetaKey(installKey)).Scan(&raw)
	if err != nil || len(raw) == 0 || len(raw) > voiceStampMaxBytes {
		return out
	}
	var doc voiceStampDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc.Schema != voiceStampSchema || len(doc.Entries) > voiceStampMaxEntries {
		return out
	}
	for k, st := range doc.Entries {
		if st.valid() && k == strings.ToUpper(k) {
			out[k] = st
		}
	}
	return out
}

func (b *VoicePackBackend) saveVoiceStamps(ctx context.Context, installKey string, stamps map[string]voiceFileStamp) error {
	if b.DB == nil || installKey == "" {
		return nil
	}
	clean := make(map[string]voiceFileStamp, len(stamps))
	for k, st := range stamps {
		if len(clean) >= voiceStampMaxEntries {
			break
		}
		if st.valid() {
			clean[strings.ToUpper(k)] = st
		}
	}
	raw, err := json.Marshal(voiceStampDoc{Schema: voiceStampSchema, Entries: clean})
	if err != nil || len(raw) > voiceStampMaxBytes {
		return err
	}
	key := voiceStampMetaKey(installKey)
	return b.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO app_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			key, string(raw),
		)
		return err
	})
}

type voiceScanRoot interface {
	Lstat(string) (os.FileInfo, error)
	Open(string) (*os.File, error)
}

// statHashMaybeCached 优先命中已校验的 NTFS 句柄+首尾抽样指纹，未命中或失效时在同一句柄上回退完整 MD5 并刷新指纹。
func statHashMaybeCached(root voiceScanRoot, rel string, stamps map[string]voiceFileStamp) (size int64, digest string, exists bool, hit bool, newStamp voiceFileStamp, stampOK bool, err error) {
	info, err := root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, "", false, false, voiceFileStamp{}, false, nil
		}
		return 0, "", false, false, voiceFileStamp{}, false, err
	}
	if !info.Mode().IsRegular() || downloadReparse(info) {
		return 0, "", false, false, voiceFileStamp{}, false, voicepack.ErrPathUnsafe
	}
	f, err := root.Open(rel)
	if err != nil {
		// 文件可能在 Lstat 后被回滚删除，与扫描时已缺失一样，由调用方清除旧指纹。
		if errors.Is(err, os.ErrNotExist) {
			return 0, "", false, false, voiceFileStamp{}, false, nil
		}
		return 0, "", false, false, voiceFileStamp{}, false, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return 0, "", false, false, voiceFileStamp{}, false, err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return 0, "", false, false, voiceFileStamp{}, false, voicepack.ErrPathUnsafe
	}

	key := strings.ToUpper(rel)
	live, liveErr := computeVoiceFileStamp(f)
	if errors.Is(liveErr, voicepack.ErrPathUnsafe) {
		return 0, "", false, false, voiceFileStamp{}, false, voicepack.ErrPathUnsafe
	}
	if liveErr == nil && stamps != nil {
		if prev, ok := stamps[key]; ok && prev.valid() && prev.sameHandleAndSample(live) {
			return live.Size, prev.MD5, true, true, prev, true, nil
		}
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, "", false, false, voiceFileStamp{}, false, err
	}
	h := md5.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", false, false, voiceFileStamp{}, false, err
	}
	digest = hex.EncodeToString(h.Sum(nil))
	if liveErr == nil {
		if after, afterErr := computeVoiceFileStamp(f); afterErr == nil && after.sameHandleAndSample(live) && after.Size == n {
			after.MD5 = digest
			return n, digest, true, false, after, true, nil
		}
	}
	return n, digest, true, false, voiceFileStamp{}, false, nil
}
