// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"

	"github.com/nerv-base/Oddward/internal/launcher"
)

// nativeSession adapts the native login session to the game seam. The login
// window belongs to the session, so the launcher's own login panel stays off.
type nativeSession struct{ session nativeSessionAPI }

// nativeSessionAPI is the part of session.Session the game seam needs.
type nativeSessionAPI interface {
	Wait(context.Context) (uint32, error)
	Close() error
}

var errNativeLogin = errors.New("登录由原生登录窗口处理")

func (s nativeSession) Notices() <-chan launcher.GameNotice { return nil }

func (s nativeSession) Wait(ctx context.Context) error {
	code, err := s.session.Wait(ctx)
	if err != nil {
		return err
	}
	if code != 0 {
		return &launcher.GameExitError{Code: code}
	}
	return nil
}

func (s nativeSession) Close() error { return s.session.Close() }

func (nativeSession) SendCode(context.Context, string) error { return errNativeLogin }
func (nativeSession) LoginPhone(context.Context, string, string, bool) error {
	return errNativeLogin
}
func (nativeSession) LoginSaved(context.Context, string) error { return errNativeLogin }
func (nativeSession) Forget(context.Context, string) error     { return errNativeLogin }
