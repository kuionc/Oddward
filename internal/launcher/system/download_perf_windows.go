// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func perfFileReadable(f *os.File) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrPerfProfile
	}
	return nil
}

func replacePerfFile(root *os.Root, dir, stage, name string) error {
	from, err := windows.UTF16PtrFromString(filepath.Join(dir, stage))
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// downloadPerfVolumeKey binds disk measurements to the actual Windows volume
// GUID, so drive-letter changes do not transfer history to a different disk.
func downloadPerfVolumeKey(root string) (string, error) {
	guid, err := downloadVolumeGUID(root)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(strings.ToUpper(guid)))
	return hex.EncodeToString(sum[:]), nil
}

func downloadVolumeGUID(root string) (string, error) {
	if !filepath.IsAbs(root) || strings.ContainsAny(root, "\x00\r\n") {
		return "", ErrPerfProfile
	}
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", ErrPerfProfile
	}
	mount := make([]uint16, windows.MAX_PATH+1)
	if err = windows.GetVolumePathName(path, &mount[0], uint32(len(mount))); err != nil {
		return "", ErrPerfProfile
	}
	guid := make([]uint16, windows.MAX_PATH+1)
	if err = windows.GetVolumeNameForVolumeMountPoint(&mount[0], &guid[0], uint32(len(guid))); err != nil {
		return "", ErrPerfProfile
	}
	return windows.UTF16ToString(guid), nil
}
