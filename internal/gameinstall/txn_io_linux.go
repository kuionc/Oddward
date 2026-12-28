//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func (st txnStamp) valid() bool {
	return st.Size > 0 && st.Ino != 0
}

func (st txnStamp) fileID() string {
	return formatLinuxFileID(st.Dev, st.Ino)
}

func formatLinuxFileID(dev, ino uint64) string {
	return fmt.Sprintf("%016x:%016x", dev, ino)
}

func txnReparse(st os.FileInfo) bool {
	return st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

func txnAbsoluteSafe(name string) error {
	if !filepath.IsAbs(name) {
		return ErrUnsafeTarget
	}
	clean := filepath.Clean(name)
	root := string(filepath.Separator)
	if clean == root {
		return nil
	}
	current := root
	for _, part := range strings.Split(strings.TrimPrefix(clean, root), root) {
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
	info, err := f.Stat()
	if err != nil {
		return txnStamp{}, err
	}
	if !info.Mode().IsRegular() {
		return txnStamp{}, ErrUnsafeTarget
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return txnStamp{}, ErrUnsafeTarget
	}
	if st.Nlink != 1 {
		return txnStamp{}, ErrUnsafeTarget
	}
	return txnStamp{
		Dev:       uint64(st.Dev),
		Ino:       st.Ino,
		Size:      info.Size(),
		MtimeUnix: st.Mtim.Nano(),
	}, nil
}

func handleChangeTime(f *os.File) (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, ErrUnsafeTarget
	}
	return st.Ctim.Nano(), nil
}

func diskFreeBytes(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	blockSize := uint64(st.Bsize)
	available := st.Bavail * blockSize
	const maxInt64 = uint64(^uint64(0) >> 1)
	if available > maxInt64 {
		return int64(maxInt64), nil
	}
	return int64(available), nil
}
