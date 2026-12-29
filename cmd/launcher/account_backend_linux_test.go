// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"strings"
	"testing"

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
