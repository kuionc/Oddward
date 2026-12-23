// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

import (
	"errors"

	"github.com/nerv-base/Oddward/internal/cnlogin/sdkhost"
)

// hostDisconnected recognizes the host failures that mean the SDK connection
// can no longer carry frames.
func hostDisconnected(err error) bool {
	return errors.Is(err, sdkhost.ErrIdentity) || errors.Is(err, sdkhost.ErrClosed)
}
