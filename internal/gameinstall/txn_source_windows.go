//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Volume names come from already opened handles, not drive-letter comparisons.
// GUID names disambiguate serial-number collisions and drive aliases. Unknown
// identity fails closed; mount-point reparses are rejected separately.
func txnVolumeID(root *os.Root) (txnVolume, error) {
	f, err := root.Open(".")
	if err != nil {
		return txnVolume{}, err
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return txnVolume{}, err
	}
	path, err := txnGUIDHandlePath(f)
	if err != nil {
		return txnVolume{}, err
	}
	end := strings.Index(path, `}\`)
	return txnVolume{GUID: strings.ToUpper(path[:end+2]), Serial: info.VolumeSerialNumber}, nil
}

func txnGUIDRootPath(root *os.Root) (string, error) {
	f, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer f.Close()
	return txnGUIDHandlePath(f)
}

func txnOpenedRootPath(root *os.Root) (string, error) {
	return txnGUIDRootPath(root)
}

func txnGUIDHandlePath(f *os.File) (string, error) {
	const volumeNameGUID = 0x1
	name := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &name[0], uint32(len(name)), volumeNameGUID)
	if err != nil {
		return "", err
	}
	if n == 0 || n >= uint32(len(name)) {
		return "", ErrUnsafeTarget
	}
	path := windows.UTF16ToString(name[:n])
	if !strings.HasPrefix(strings.ToLower(path), `\\?\volume{`) || !strings.Contains(path, `}\`) {
		return "", ErrUnsafeTarget
	}
	return path, nil
}

func txnSourceRootValid(source, root string) error {
	if err := txnAbsoluteSafe(source); err != nil {
		return err
	}
	if txnPathsOverlap(source, root) {
		return ErrUnsafeTarget
	}
	p, err := windows.UTF16PtrFromString(filepath.VolumeName(source) + `\`)
	if err != nil {
		return err
	}
	kind := windows.GetDriveType(p)
	if kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
		return ErrUnsafeTarget
	}
	return nil
}
