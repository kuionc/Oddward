// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package gamedl

import (
	"os"
	"syscall"
)

func checkSingleLink(f *os.File, path, op string) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return failure(ErrPathUnsafe, op, path, nil)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return failure(ErrPathUnsafe, "blob identity", path, nil)
	}
	if st.Nlink != 1 {
		return failure(ErrPathUnsafe, "hardlinked blob", path, nil)
	}
	return nil
}
