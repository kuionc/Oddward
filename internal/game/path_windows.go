// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package game

import (
	"errors"
	"fmt"
	"strings"
)

// rejectUnsupportedPathForm rejects path syntax this milestone does not support, before
// any filesystem or network access. Supported: drive-absolute local paths ("C:\...") and
// paths relative to the current directory. Rejected: UNC shares ("\\server\share",
// "//server/share"), device and extended-length namespaces ("\\?\", "\\.\") and the
// drive-relative ("C:game") and root-relative ("\game") forms that name no volume.
func rejectUnsupportedPathForm(p string) error {
	if p == "" {
		return errors.New("path is empty")
	}
	if strings.ContainsRune(p, 0) {
		return fmt.Errorf("unsupported path form %q: contains a NUL byte", p)
	}
	if len(p) > 1 && (p[0] == '\\' || p[0] == '/') && (p[1] == '\\' || p[1] == '/') {
		return fmt.Errorf("unsupported path form %q: UNC, device and extended-length namespace paths are not supported", p)
	}
	if p[0] == '\\' || p[0] == '/' {
		return fmt.Errorf("unsupported path form %q: root-relative paths are not supported", p)
	}
	if len(p) > 1 && p[1] == ':' && (len(p) < 3 || (p[2] != '\\' && p[2] != '/')) {
		return fmt.Errorf("unsupported path form %q: drive-relative paths are not supported", p)
	}
	return nil
}

// volumeRoot returns the "X:\" root of the volume a drive-absolute path names.
func volumeRoot(p string) (string, error) {
	if len(p) < 3 || !isASCIILetter(p[0]) || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return "", fmt.Errorf("unsupported path form %q: not a drive-absolute local path", p)
	}
	return p[:2] + `\`, nil
}

func isASCIILetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// classifyDriveType accepts only the volume kinds this milestone supports. A mapped
// network drive is rejected by kind, before any resolution reaches the share.
func classifyDriveType(kind uint32) error {
	switch kind {
	case driveFixed, driveRemovable:
		return nil
	case driveRemote:
		return errors.New("volume is a mapped network drive, which this milestone does not support")
	case driveCDROM:
		return errors.New("volume is optical media, which this milestone does not support")
	case driveRAMDisk:
		return errors.New("volume is a RAM disk, which this milestone does not support")
	case driveUnknown, driveNoRootDir:
		return fmt.Errorf("volume type %d cannot hold a supported installation", kind)
	default:
		return fmt.Errorf("unrecognized volume type %d", kind)
	}
}
