// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package gamedl

import (
	"os"

	"golang.org/x/sys/windows"
)

func checkSingleLink(f *os.File, path, op string) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 {
		return failure(ErrPathUnsafe, "hardlinked blob", path, nil)
	}
	return nil
}
