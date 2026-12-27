// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package session

import (
	"errors"

	"github.com/nerv-base/Oddward/internal/cnlogin/broker"
)

var errHostIdentity = errors.New("cnlogin/session: host process identity mismatch")

func hostIdentityMismatch() error { return errHostIdentity }

// hostDisconnected recognizes host failures returned by non-Windows host
// implementations.
func hostDisconnected(err error) bool {
	return errors.Is(err, errHostIdentity) || errors.Is(err, broker.ErrUnobserved)
}
