// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
)

var errLaunchStateUnknown = errors.New("launch state unavailable")

// LaunchGuard protects launching independently of download feature wiring.
// It fails closed when transaction state cannot be confirmed (for example when
// the shared database is unavailable), while account storage may still fall
// back to memory elsewhere.
type LaunchGuard struct {
	DB        *database.DB
	StateRoot string
	processes func(context.Context) (downloadProcesses, error)
}

func NewLaunchGuard(db *database.DB, stateRoot string) *LaunchGuard {
	return &LaunchGuard{DB: db, StateRoot: stateRoot}
}

func (g *LaunchGuard) observe(ctx context.Context) (downloadProcesses, error) {
	if g != nil && g.processes != nil {
		return g.processes(ctx)
	}
	return observeDownloadProcesses(ctx)
}

func checkInstallLaunch(ctx context.Context, db *database.DB, stateRoot, root string, observe func(context.Context) (downloadProcesses, error)) error {
	if db == nil || stateRoot == "" {
		return errLaunchStateUnknown
	}
	store, err := gameinstall.NewStore(db, filepath.Join(stateRoot, "installs"))
	if err != nil {
		return fmt.Errorf("%w: %v", errLaunchStateUnknown, err)
	}
	if observe == nil {
		observe = observeDownloadProcesses
	}
	status, err := store.TransactionStatus(ctx, root, downloadWork(root))
	if err != nil {
		return err
	}
	if status.LaunchBlocked {
		return gameinstall.ErrRecoveryRequired
	}
	processes, err := observe(ctx)
	if err != nil {
		return errDownloadProcessCheck
	}
	if processes.official {
		return errDownloadOfficial
	}
	if processes.game {
		return errDownloadGame
	}
	return nil
}

func (g *LaunchGuard) CheckLaunch(ctx context.Context, root string) error {
	if g == nil {
		return errLaunchStateUnknown
	}
	return checkInstallLaunch(ctx, g.DB, g.StateRoot, root, g.observe)
}

func (g *LaunchGuard) BeginLaunch(ctx context.Context, root string) (func(), error) {
	lock, err := acquireDownloadMutation(root)
	if err != nil {
		return nil, err
	}
	if err := g.CheckLaunch(ctx, root); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}
