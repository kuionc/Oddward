//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"os"
	"path/filepath"
	"syscall"
)

// txnVolumeID identifies the filesystem by its device number on Linux.
func txnVolumeID(root *os.Root) (txnVolume, error) {
	f, err := root.Open(".")
	if err != nil {
		return txnVolume{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return txnVolume{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return txnVolume{}, ErrUnsafeTarget
	}
	return txnVolume{Dev: uint64(st.Dev)}, nil
}

func txnOpenedRootPath(root *os.Root) (string, error) {
	name := root.Name()
	if name == "" || !filepath.IsAbs(name) {
		return "", ErrUnsafeTarget
	}
	return filepath.Clean(name), nil
}

func txnLocalFilesystem(path string) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return err
	}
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
	switch int64(st.Type) {
	case nfsSuperMagic, smbSuperMagic, cifsMagic, smb2Magic, afsSuperMagic,
		ninePSuperMagic, cephSuperMagic, glusterfsSuperMagic, codaSuperMagic:
		return ErrUnsafeTarget
	}
	return nil
}

func txnSourceRootValid(source, root string) error {
	if err := txnAbsoluteSafe(source); err != nil {
		return err
	}
	if txnPathsOverlap(source, root) {
		return ErrUnsafeTarget
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if txnReparse(info) || !info.IsDir() {
		return ErrUnsafeTarget
	}
	return txnLocalFilesystem(source)
}
