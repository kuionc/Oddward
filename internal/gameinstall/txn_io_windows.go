//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (st txnStamp) valid() bool {
	return st.Size > 0 && (st.VolumeSerial != 0 || st.IndexHigh != 0 || st.IndexLow != 0)
}

func (st txnStamp) fileID() string {
	return formatFileID(st.VolumeSerial, st.IndexHigh, st.IndexLow)
}

func formatFileID(vol, hi, lo uint32) string {
	const hexDigits = "0123456789abcdef"
	var buf [25]byte
	for i := 7; i >= 0; i-- {
		buf[i] = hexDigits[vol&0xf]
		vol >>= 4
	}
	buf[8] = ':'
	for i := 16; i >= 9; i-- {
		buf[i] = hexDigits[hi&0xf]
		hi >>= 4
	}
	for i := 24; i >= 17; i-- {
		buf[i] = hexDigits[lo&0xf]
		lo >>= 4
	}
	return string(buf[:])
}

func txnReparse(st os.FileInfo) bool {
	if st.Mode()&os.ModeSymlink != 0 {
		return true
	}
	data, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func txnAbsoluteSafe(name string) error {
	if !filepath.IsAbs(name) {
		return ErrUnsafeTarget
	}
	clean := filepath.Clean(name)
	volume := filepath.VolumeName(clean)
	if len(volume) != 2 || strings.HasPrefix(clean, `\\`) {
		return ErrUnsafeTarget
	}
	current := volume + string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(clean, current), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		st, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if txnReparse(st) || !st.IsDir() {
			return ErrUnsafeTarget
		}
	}
	return nil
}

func txnHandleStamp(f *os.File) (txnStamp, error) {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return txnStamp{}, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return txnStamp{}, ErrUnsafeTarget
	}
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return txnStamp{}, ErrUnsafeTarget
	}
	if info.NumberOfLinks != 1 {
		return txnStamp{}, ErrUnsafeTarget
	}
	return txnStamp{
		VolumeSerial: info.VolumeSerialNumber,
		IndexHigh:    info.FileIndexHigh,
		IndexLow:     info.FileIndexLow,
		Size:         int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow),
		MtimeUnix:    info.LastWriteTime.Nanoseconds(),
	}, nil
}

func handleChangeTime(f *os.File) (int64, error) {
	var basic struct {
		created, accessed, written, changed int64
		attrs, padding                      uint32
	}
	if err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))); err != nil {
		return 0, err
	}
	return basic.changed, nil
}

func diskFreeBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(p, &available, nil, nil); err != nil {
		return 0, err
	}
	if available > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1), nil
	}
	return int64(available), nil
}
