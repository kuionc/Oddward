// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

import (
	"context"
	"errors"

	"github.com/nerv-base/Oddward/internal/process"
)

type overlayBinder interface {
	BindOverlay(context.Context, process.Identity, uintptr, uintptr) error
	EmbedOverlay(context.Context, process.Identity, uintptr, uintptr) error
}

var errNoOverlayBinding = errors.New("cnlogin/session: host does not support window binding")

// BindOverlay forwards the owned helper window binding request to the Windows
// broker host.
func (h *remoteHost) BindOverlay(ctx context.Context, ui process.Identity, window, gameWindow uintptr) error {
	binder, ok := h.client.(overlayBinder)
	if !ok {
		return errNoOverlayBinding
	}
	return binder.BindOverlay(ctx, ui, window, gameWindow)
}

// EmbedOverlay forwards the owned helper child-window request to the Windows
// broker host.
func (h *remoteHost) EmbedOverlay(ctx context.Context, ui process.Identity, window, gameWindow uintptr) error {
	binder, ok := h.client.(overlayBinder)
	if !ok {
		return errNoOverlayBinding
	}
	return binder.EmbedOverlay(ctx, ui, window, gameWindow)
}
