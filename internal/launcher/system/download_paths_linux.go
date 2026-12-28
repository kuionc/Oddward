// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nerv-base/Oddward/internal/gameres"
)

func downloadValidatePath(path string) error {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\x00\r\n") {
		return gameres.ErrPathUnsafe
	}
	current := filepath.Clean(path)
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(current, &st)
		if err == nil {
			if linuxNetworkFilesystem(int64(st.Type)) {
				return gameres.ErrPathUnsafe
			}
			return nil
		}
		if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ENOTDIR) {
			return err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return err
		}
		current = parent
	}
}

func linuxNetworkFilesystem(kind int64) bool {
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
		return true
	}
	return false
}

func downloadReparse(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

func downloadFree(path string) (int64, error) {
	current := filepath.Clean(path)
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(current, &st)
		if err == nil {
			available := uint64(st.Bavail) * uint64(st.Bsize)
			const maxInt64 = uint64(^uint64(0) >> 1)
			if available > maxInt64 {
				return int64(maxInt64), nil
			}
			return int64(available), nil
		}
		if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ENOTDIR) {
			return 0, err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return 0, err
		}
		current = parent
	}
}

func downloadPathKey(path string) string { return path }

func downloadSamePath(a, b string) bool { return a == b }

func downloadRelativePath(parent, child string) (string, error) {
	return filepath.Rel(parent, child)
}
