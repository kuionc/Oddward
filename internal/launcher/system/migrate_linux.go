// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"fmt"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
)

func validateMigrationTarget(_ string, target string) error {
	root, _, err := launch.ValidateNewInstallRoot(target)
	if err != nil {
		return fmt.Errorf("%w: %v", gameinstall.ErrUnsafeTarget, err)
	}
	if !downloadSamePath(root, target) {
		return gameinstall.ErrUnsafeTarget
	}
	return nil
}

func migrationVoicePending(context.Context, *database.DB, string) error { return nil }
