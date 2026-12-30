// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package game

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
)

// checkLocalVolume rejects known network filesystems by statfs type. Linux has
// no drive-letter classification; a missing path is classified by its nearest
// existing ancestor because new installation directories may not exist yet.
func checkLocalVolume(p string) error {
	if _, err := volumeRoot(p); err != nil {
		return err
	}
	cur := filepath.Clean(p)
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(cur, &st)
		if err == nil {
			if err := classifyLinuxFSType(int64(st.Type)); err != nil {
				return fmt.Errorf("volume for %q: %w", cur, err)
			}
			return nil
		}
		if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ENOTDIR) {
			return fmt.Errorf("volume for %q: %w", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("volume for %q: %w", cur, err)
		}
		cur = parent
	}
}

func classifyLinuxFSType(kind int64) error {
	const (
		nfsSuperMagic       = 0x6969
		smbSuperMagic       = 0x517b
		cifsMagic           = 0xff534d42
		smb2Magic           = 0xfe534d42
		afsSuperMagic       = 0x5346414f
		ninePSuperMagic     = 0x01021997
		cephSuperMagic      = 0x00c36400
		glusterfsSuperMagic = 0x5346314d
		codaSuperMagic      = 0x73757245
	)
	switch kind {
	case nfsSuperMagic, smbSuperMagic, cifsMagic, smb2Magic, afsSuperMagic,
		ninePSuperMagic, cephSuperMagic, glusterfsSuperMagic, codaSuperMagic:
		return errors.New("network filesystems are not supported")
	}
	return nil
}
