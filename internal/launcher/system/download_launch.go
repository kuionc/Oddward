// SPDX-License-Identifier: GPL-3.0-or-later

package system

import "context"

// DownloadErrorMessage converts download failures into the short messages the
// launcher shows without exposing internal sentinels.
func DownloadErrorMessage(err error) string { return downloadMessage(err) }

// CheckLaunch verifies that an installation is not waiting for transaction or
// preload recovery before it is prepared for launch.
func (b *GameDownloadBackend) CheckLaunch(ctx context.Context, root string) error {
	if b == nil {
		return errLaunchStateUnknown
	}
	return checkInstallLaunch(ctx, b.DB, b.StateRoot, root, b.observe)
}

// BeginLaunch pauses prebuild work and keeps the mutation exclusion alive until
// the returned release function is called. The game start must happen while the
// release function remains deferred.
func (b *GameDownloadBackend) BeginLaunch(ctx context.Context, root string) (func(), error) {
	resume, err := b.suspendPrebuild(ctx)
	if err != nil {
		return nil, err
	}
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		resume()
		return nil, err
	}
	if err := b.checkLaunch(ctx, root); err != nil {
		_ = lock.Close()
		resume()
		return nil, err
	}
	return func() {
		_ = lock.Close()
		resume()
	}, nil
}
