// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

// Package winepath provides the Linux Wine drive resolver. Windows uses native
// drive paths directly; this stub keeps shared preflight code buildable.
package winepath

import "errors"

var (
	ErrInvalidPath    = errors.New("cnlogin/winepath: invalid path")
	ErrInvalidMapping = errors.New("cnlogin/winepath: invalid drive mapping")
)

func DriveBase(string, byte) (string, bool, error) { return "", false, nil }
func HostToWindows(string, string) (string, error) { return "", ErrInvalidPath }
func WindowsToHost(string, string) (string, error) { return "", ErrInvalidPath }
func InferPrefix(string) string                    { return "" }
