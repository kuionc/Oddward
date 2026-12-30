// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"os"

	"github.com/nerv-base/Oddward/internal/voicepack"
	"golang.org/x/sys/windows"
)

func voiceHandleInfo(f *os.File) (voiceHandleIdentity, int64, error) {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return voiceHandleIdentity{}, 0, voicepack.ErrPathUnsafe
	}
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return voiceHandleIdentity{}, 0, voicepack.ErrPathUnsafe
	}
	if info.NumberOfLinks != 1 {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size < 0 {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	return voiceHandleIdentity{
		VolumeSerial: info.VolumeSerialNumber,
		IndexHigh:    info.FileIndexHigh,
		IndexLow:     info.FileIndexLow,
		MtimeUnix:    info.LastWriteTime.Nanoseconds(),
	}, size, nil
}
