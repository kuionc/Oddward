// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package main

import (
	"context"
	"log"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/launcher/system"
)

func newApplicationShell(demo bool, db *database.DB, version string) *launcher.Shell {
	model := state.InitialNormal()
	if demo {
		model = state.Initial()
	}
	shell := launcher.NewShell(model)
	shell.FixedWindow = true
	if !demo {
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		play, err := system.ClaimOpening(ctx, db, version)
		if err != nil {
			log.Printf("无法记录首次启动，跳过开场：%v", err)
		}
		shell.PlayOpening = play
	}
	return shell
}
