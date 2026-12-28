// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gameinstall"
)

// validateMigrationTarget allows the game to live outside the Proton prefix;
// MigrateGame separately validates both directories, local volume safety and
// non-overlap before copying.
func validateMigrationTarget(_ string, target string) error {
	if target == "" || strings.ContainsAny(target, "\x00\r\n") || !filepath.IsAbs(target) {
		return gameinstall.ErrUnsafeTarget
	}
	return nil
}

func migrationVoicePending(ctx context.Context, db *database.DB, key string) error {
	voice := &VoicePackBackend{DB: db}
	pending, err := voice.listUnfinishedVoiceTxns(ctx, key)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return errMigrationBusy
	}
	return nil
}
