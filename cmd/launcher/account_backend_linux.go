// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type linuxAccountBackendRuntime struct {
	path       string
	flagValue  string
	envValue   string
	activeKind string
	mu         sync.Mutex
	probe      func(context.Context) accounts.LinuxBackendProbe
}

func newLinuxAccountBackendRuntime(path, flagValue, envValue, activeKind string) *linuxAccountBackendRuntime {
	return &linuxAccountBackendRuntime{
		path: path, flagValue: strings.TrimSpace(flagValue), envValue: strings.TrimSpace(envValue),
		activeKind: activeKind, probe: accounts.ProbeLinuxAccountBackends,
	}
}

func (r *linuxAccountBackendRuntime) DetectAccountStorage(ctx context.Context) (state.AccountBackendStatus, error) {
	if err := ctx.Err(); err != nil {
		return state.AccountBackendStatus{}, err
	}
	stored, err := loadLinuxAccountPreference(r.path)
	if err != nil {
		return state.AccountBackendStatus{}, err
	}
	effective, err := resolveLinuxAccountBackend(r.flagValue, r.envValue, stored)
	if err != nil {
		return state.AccountBackendStatus{}, err
	}
	override := ""
	if r.flagValue != "" {
		override = "命令行 --account-backend"
	} else if r.envValue != "" {
		override = "环境变量 ODDWARD_ACCOUNT_BACKEND"
	}
	probe := r.probe(ctx)
	return state.AccountBackendStatus{
		Stored: string(stored), Effective: string(effective), Override: override,
		ActiveStorageKind:      r.activeKind,
		SecretServiceAvailable: probe.SecretServiceAvailable, SecretServiceError: probe.SecretServiceError,
		BitwardenAvailable: probe.BitwardenAvailable, BitwardenError: probe.BitwardenError, BitwardenSummary: probe.BitwardenSummary,
	}, nil
}

func (r *linuxAccountBackendRuntime) SaveAccountStorage(ctx context.Context, backend string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	choice, err := accounts.ParseAccountBackend(backend)
	if err != nil {
		return err
	}
	if choice == accounts.BackendMemory {
		return errors.New("内存会话仅作为不可用回退，不能作为持久化后端选择")
	}
	return saveLinuxAccountPreference(r.path, choice)
}
