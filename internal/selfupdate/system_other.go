// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !linux

package selfupdate

import "errors"

func freeSpace(string) (uint64, error) {
	return 0, errors.New("selfupdate: disk space query unsupported on this platform")
}

func (Layout) Restart() error {
	return errors.New("selfupdate: restart unsupported on this platform")
}
