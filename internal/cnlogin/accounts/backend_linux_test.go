// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestParseAccountBackend(t *testing.T) {
	cases := map[string]AccountBackend{
		"":                 BackendAuto,
		"auto":             BackendAuto,
		" SECRET-SERVICE ": BackendSecretService,
		"bitwarden":        BackendBitwarden,
		"memory":           BackendMemory,
	}
	for input, want := range cases {
		got, err := ParseAccountBackend(input)
		if err != nil || got != want {
			t.Fatalf("ParseAccountBackend(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := ParseAccountBackend("keychain"); err == nil {
		t.Fatal("unknown backend accepted")
	}
}

func TestSelectLinuxProtectorOrderAndFallback(t *testing.T) {
	ctx := context.Background()
	secretErr := errors.New("no secret service")
	bitwardenErr := errors.New("bw not logged in")
	var calls []string
	openSecret := func(context.Context) (KeyProtector, error) {
		calls = append(calls, "secret")
		return nil, secretErr
	}
	openBitwarden := func(context.Context) (KeyProtector, error) {
		calls = append(calls, "bitwarden")
		return newFakeProtector(t), nil
	}
	p, err := selectLinuxProtector(ctx, BackendAuto, openSecret, openBitwarden, nil)
	if err != nil || p == nil {
		t.Fatalf("auto fallback = %v, %v", p, err)
	}
	if len(calls) != 2 || calls[0] != "secret" || calls[1] != "bitwarden" {
		t.Fatalf("auto order = %v", calls)
	}

	calls = nil
	p, err = selectLinuxProtector(ctx, BackendAuto, func(context.Context) (KeyProtector, error) {
		return nil, secretErr
	}, func(context.Context) (KeyProtector, error) {
		return nil, bitwardenErr
	}, func(format string, args ...any) { calls = append(calls, "logged") })
	if err != nil || p != nil {
		t.Fatalf("all unavailable = %v, %v; want memory fallback", p, err)
	}
	if len(calls) != 2 {
		t.Fatalf("unavailable fallbacks logged %d times, want 2", len(calls))
	}

	// Dismissing the Secret Service unlock must not ask Bitwarden for a
	// second unlock; auto falls straight back to memory.
	calls = nil
	p, err = selectLinuxProtector(ctx, BackendAuto, func(context.Context) (KeyProtector, error) {
		return nil, fmt.Errorf("%w: %w: prompt dismissed", ErrKeyUnavailable, errKeyCancelled)
	}, func(context.Context) (KeyProtector, error) {
		calls = append(calls, "bitwarden-opened")
		return newFakeProtector(t), nil
	}, func(string, ...any) { calls = append(calls, "logged") })
	if err != nil || p != nil {
		t.Fatalf("cancelled secret service = %v, %v; want memory fallback", p, err)
	}
	for _, call := range calls {
		if call == "bitwarden-opened" {
			t.Fatal("cancelled secret service still opened Bitwarden")
		}
	}

	calls = nil
	if p, err := selectLinuxProtector(ctx, BackendMemory, func(context.Context) (KeyProtector, error) {
		return nil, secretErr
	}, func(context.Context) (KeyProtector, error) {
		return newFakeProtector(t), nil
	}, nil); p != nil || err != nil {
		t.Fatalf("memory backend = %v, %v", p, err)
	}
	if len(calls) != 0 {
		t.Fatalf("memory backend opened other backends: %v", calls)
	}
}
