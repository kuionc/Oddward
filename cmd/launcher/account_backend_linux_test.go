// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
)

func TestLinuxAccountBackendRuntimeDetectSaveAndOverride(t *testing.T) {
	path := t.TempDir() + "/account-backend.json"
	probe := accounts.LinuxBackendProbe{
		SecretServiceAvailable: false, SecretServiceError: "The name is not activatable",
		BitwardenAvailable: false, BitwardenError: "Bitwarden CLI is not logged in; run bw login first",
	}
	rt := newLinuxAccountBackendRuntime(path, "", "", "memory")
	rt.probe = func(context.Context) accounts.LinuxBackendProbe { return probe }
	status, err := rt.DetectAccountStorage(context.Background())
	if err != nil || status.Stored != "auto" || status.Effective != "auto" || status.ActiveStorageKind != "memory" ||
		status.SecretServiceAvailable || !strings.Contains(status.SecretServiceError, "not activatable") ||
		status.BitwardenAvailable || !strings.Contains(status.BitwardenError, "not logged in") {
		t.Fatalf("initial status = %+v %v", status, err)
	}
	if err := rt.SaveAccountStorage(context.Background(), "bitwarden"); err != nil {
		t.Fatal(err)
	}
	if got, err := loadLinuxAccountPreference(path); err != nil || got != accounts.BackendBitwarden {
		t.Fatalf("stored preference = %q %v", got, err)
	}
	status, err = rt.DetectAccountStorage(context.Background())
	if err != nil || status.Stored != "bitwarden" || status.Effective != "bitwarden" || status.Override != "" {
		t.Fatalf("saved status = %+v %v", status, err)
	}
	if err := rt.SaveAccountStorage(context.Background(), "memory"); err == nil {
		t.Fatal("memory accepted as persistent selection")
	}

	override := newLinuxAccountBackendRuntime(path, "secret-service", "", "memory")
	override.probe = func(context.Context) accounts.LinuxBackendProbe { return probe }
	status, err = override.DetectAccountStorage(context.Background())
	if err != nil || status.Stored != "bitwarden" || status.Effective != "secret-service" || !strings.Contains(status.Override, "--account-backend") {
		t.Fatalf("override status = %+v %v", status, err)
	}
	envOverride := newLinuxAccountBackendRuntime(path, "", "bitwarden", "memory")
	envOverride.probe = func(context.Context) accounts.LinuxBackendProbe { return probe }
	status, err = envOverride.DetectAccountStorage(context.Background())
	if err != nil || status.Effective != "bitwarden" || !strings.Contains(status.Override, "ODDWARD_ACCOUNT_BACKEND") {
		t.Fatalf("env override status = %+v %v", status, err)
	}
}

func TestLinuxAccountBackendStatusDoesNotProbeAndDetectHonorsCancellation(t *testing.T) {
	path := t.TempDir() + "/account-backend.json"
	rt := newLinuxAccountBackendRuntime(path, "", "", "memory")
	called := 0
	rt.probe = func(context.Context) accounts.LinuxBackendProbe {
		called++
		return accounts.LinuxBackendProbe{}
	}
	if status, err := rt.StatusAccountStorage(); err != nil || status.Stored != "auto" || status.ActiveStorageKind != "memory" {
		t.Fatalf("status = %+v %v", status, err)
	}
	if called != 0 {
		t.Fatalf("startup status called external probe %d times", called)
	}
	if err := rt.SaveAccountStorage(context.Background(), "bitwarden"); err != nil {
		t.Fatal(err)
	}
	// Simulate a restart: a fresh runtime must read the saved bitwarden choice.
	reloaded := newLinuxAccountBackendRuntime(path, "", "", "memory")
	reloaded.probe = func(context.Context) accounts.LinuxBackendProbe { return accounts.LinuxBackendProbe{} }
	if status, err := reloaded.StatusAccountStorage(); err != nil || status.Stored != "bitwarden" || status.Effective != "bitwarden" {
		t.Fatalf("reloaded status = %+v %v", status, err)
	}

	rt.probe = func(ctx context.Context) accounts.LinuxBackendProbe {
		<-ctx.Done()
		return accounts.LinuxBackendProbe{BitwardenError: "probe timed out"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	status, err := rt.DetectAccountStorage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("DetectAccountStorage ignored context cancellation")
	}
	if status.BitwardenError != "probe timed out" {
		t.Fatalf("timed out probe status = %+v", status)
	}
}

func TestLinuxAccountBackendRuntimeDetectsUpgradedActiveKind(t *testing.T) {
	path := t.TempDir() + "/account-backend.json"
	rt := newLinuxAccountBackendRuntime(path, "", "", "memory")
	rt.probe = func(context.Context) accounts.LinuxBackendProbe {
		rt.setActiveKind("secret-service")
		return accounts.LinuxBackendProbe{SecretServiceAvailable: true, BitwardenAvailable: true, BitwardenSummary: "已解锁"}
	}
	status, err := rt.DetectAccountStorage(context.Background())
	if err != nil || status.ActiveStorageKind != "secret-service" || !status.SecretServiceAvailable {
		t.Fatalf("detected status = %+v %v", status, err)
	}
	if status, err := rt.StatusAccountStorage(); err != nil || status.ActiveStorageKind != "secret-service" {
		t.Fatalf("status after upgrade = %+v %v", status, err)
	}
}
