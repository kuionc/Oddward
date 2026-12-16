// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// StorageBackend inspects launcher-owned disk usage and safely clears
// explicitly allowlisted cache directories off the UI thread.
type StorageBackend interface {
	Scan(ctx context.Context) (state.StorageUsage, error)
	Clear(ctx context.Context, kind state.StorageCacheKind) (freed int64, after state.StorageUsage, hasAfter bool, err error)
}
