// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"context"

	"github.com/nerv-base/Oddward/internal/database"
)

func validateMigrationTarget(string, string) error { return nil }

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
