// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/launcher/state"
)

const linuxAccountProbeTimeout = 3 * time.Second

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

// StatusAccountStorage reads only the local preference and active session kind.
// It never starts external probes, so startup can paint the window first.
func (r *linuxAccountBackendRuntime) StatusAccountStorage() (state.AccountBackendStatus, error) {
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
	return state.AccountBackendStatus{
		Stored: string(stored), Effective: string(effective), Override: override,
		ActiveStorageKind: r.activeStorageKind(),
	}, nil
}

func (r *linuxAccountBackendRuntime) setActiveKind(kind string) {
	r.mu.Lock()
	r.activeKind = kind
	r.mu.Unlock()
}

func (r *linuxAccountBackendRuntime) activeStorageKind() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.activeKind
}

func (r *linuxAccountBackendRuntime) DetectAccountStorage(ctx context.Context) (state.AccountBackendStatus, error) {
	if err := ctx.Err(); err != nil {
		return state.AccountBackendStatus{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, linuxAccountProbeTimeout)
	defer cancel()
	probe := r.probe(probeCtx)
	status, err := r.StatusAccountStorage()
	if err != nil {
		return state.AccountBackendStatus{}, err
	}
	status.SecretServiceAvailable = probe.SecretServiceAvailable
	status.SecretServiceError = probe.SecretServiceError
	status.BitwardenAvailable = probe.BitwardenAvailable
	status.BitwardenError = probe.BitwardenError
	status.BitwardenSummary = probe.BitwardenSummary
	return status, nil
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
