// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package gamedl

import (
	"crypto/md5"
	"encoding/hex"
	"os"
	"unsafe"

	"github.com/nerv-base/Oddward/internal/gameres"
	"golang.org/x/sys/windows"
)

func stampHasIdentity(s BlobStamp) bool {
	return s.VolumeSerial != 0 || s.IndexHigh != 0 || s.IndexLow != 0
}

func handleInfoForBlob(f *os.File, obj gameres.Object) (windows.ByHandleFileInformation, error) {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return info, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return info, failure(ErrPathUnsafe, "blob attributes", obj.String(), nil)
	}
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return info, failure(ErrPathUnsafe, "blob file type", obj.String(), err)
	}
	if info.NumberOfLinks != 1 {
		return info, failure(ErrPathUnsafe, "hardlinked blob", obj.String(), nil)
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size != obj.Size {
		return info, failure(ErrChecksum, "blob size", obj.String(), nil)
	}
	return info, nil
}

func computeBlobStamp(f *os.File, obj gameres.Object) (BlobStamp, error) {
	before, err := handleInfoForBlob(f, obj)
	if err != nil {
		return BlobStamp{}, err
	}
	h := md5.New()
	if obj.Size > 0 {
		var buf [blobSampleBytes]byte
		headLen := min(int64(blobSampleBytes), obj.Size)
		if err := readAtFull(f, buf[:headLen], 0); err != nil {
			return BlobStamp{}, classify("blob sample", obj.String(), err)
		}
		h.Write(buf[:headLen])
		if obj.Size > blobSampleBytes {
			tailStart := max(int64(blobSampleBytes), obj.Size-blobSampleBytes)
			tailLen := obj.Size - tailStart
			if err := readAtFull(f, buf[:tailLen], tailStart); err != nil {
				return BlobStamp{}, classify("blob sample", obj.String(), err)
			}
			h.Write(buf[:tailLen])
		}
	}
	after, err := handleInfoForBlob(f, obj)
	if err != nil {
		return BlobStamp{}, err
	}
	if before.VolumeSerialNumber != after.VolumeSerialNumber ||
		before.FileIndexHigh != after.FileIndexHigh ||
		before.FileIndexLow != after.FileIndexLow ||
		before.FileSizeHigh != after.FileSizeHigh ||
		before.FileSizeLow != after.FileSizeLow ||
		before.LastWriteTime != after.LastWriteTime {
		return BlobStamp{}, failure(ErrChecksum, "blob changed during stamp", obj.String(), nil)
	}
	// 恢复 mtime 不会还原 NTFS 的 ChangeTime。旧指纹缺少这一字段时重新验算。
	var basic struct {
		created, accessed, written, changed int64
		attrs, padding                      uint32
	}
	_ = windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	return BlobStamp{
		ChangeTime:   basic.changed,
		MD5:          obj.MD5,
		Size:         obj.Size,
		VolumeSerial: before.VolumeSerialNumber,
		IndexHigh:    before.FileIndexHigh,
		IndexLow:     before.FileIndexLow,
		MtimeUnix:    before.LastWriteTime.Nanoseconds(),
		SampleMD5:    hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func volumeSerialOfRoot(workRoot string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(workRoot)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return 0, err
	}
	return info.VolumeSerialNumber, nil
}

func sameVolumeAndStamp(dstRoot, srcRoot string, stamp BlobStamp) bool {
	dstVol, err := volumeSerialOfRoot(dstRoot)
	if err != nil {
		return false
	}
	srcVol, err := volumeSerialOfRoot(srcRoot)
	return err == nil && srcVol == dstVol && srcVol == stamp.VolumeSerial
}

func checkBlobFile(f *os.File, obj gameres.Object) error {
	_, err := handleInfoForBlob(f, obj)
	return err
}
