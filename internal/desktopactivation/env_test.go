// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package desktopactivation

import (
	"strings"
	"testing"
)

func envValue(env []string, key string) (string, bool) {
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if ok && k == key {
			return v, true
		}
	}
	return "", false
}

func TestChildEnvReplacesActivationVariables(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"XDG_ACTIVATION_TOKEN=stale",
		"DESKTOP_STARTUP_ID=stale-startup",
		"HOME=/home/test",
	}
	env := ChildEnv(base, "fresh-token")
	if got, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); !ok || got != "fresh-token" {
		t.Fatalf("XDG_ACTIVATION_TOKEN = %q, %v; want fresh-token", got, ok)
	}
	if _, ok := envValue(env, "DESKTOP_STARTUP_ID"); ok {
		t.Fatal("stale DESKTOP_STARTUP_ID was inherited")
	}
	if got, ok := envValue(env, "PATH"); !ok || got != "/usr/bin" {
		t.Fatalf("PATH = %q, %v; want preserved", got, ok)
	}
	if got, ok := envValue(env, "HOME"); !ok || got != "/home/test" {
		t.Fatalf("HOME = %q, %v; want preserved", got, ok)
	}
	if base[1] != "XDG_ACTIVATION_TOKEN=stale" {
		t.Fatal("ChildEnv mutated the base environment")
	}
}

func TestChildEnvRemovesActivationVariablesWithoutToken(t *testing.T) {
	base := []string{"XDG_ACTIVATION_TOKEN=stale", "DESKTOP_STARTUP_ID=stale", "PATH=/usr/bin"}
	for _, token := range []string{"", "bad\nvalue", "bad\rvalue", "bad\x00value", strings.Repeat("x", maxTokenBytes+1)} {
		env := ChildEnv(base, token)
		if _, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); ok {
			t.Fatalf("token %q was delivered", token)
		}
		if _, ok := envValue(env, "DESKTOP_STARTUP_ID"); ok {
			t.Fatal("stale DESKTOP_STARTUP_ID was inherited")
		}
	}
}

func TestGrantReserveFallsBackOnceAndIsSingleUse(t *testing.T) {
	next := "reserved-token"
	grant := &Grant{
		acquire: func() string {
			token := next
			next = ""
			return token
		},
		baseEnv: func() []string { return []string{"PATH=/usr/bin", "XDG_ACTIVATION_TOKEN=stale"} },
	}
	grant.Reserve()
	env := grant.Env()
	if got, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); !ok || got != "reserved-token" {
		t.Fatalf("first Env token = %q, %v; want reserved-token", got, ok)
	}
	env = grant.Env()
	if _, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); ok {
		t.Fatal("reserved token was reused")
	}
	if _, ok := envValue(env, "DESKTOP_STARTUP_ID"); ok {
		t.Fatal("stale startup id survived")
	}
}

func TestGrantPrefersFreshTokenAndDiscardsReserved(t *testing.T) {
	next := "reserved-token"
	grant := &Grant{
		acquire: func() string {
			token := next
			next = ""
			return token
		},
		baseEnv: func() []string { return []string{"PATH=/usr/bin"} },
	}
	grant.Reserve()
	next = "fresh-token"
	env := grant.Env()
	if got, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); !ok || got != "fresh-token" {
		t.Fatalf("Env token = %q, %v; want fresh-token", got, ok)
	}
	env = grant.Env()
	if _, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); ok {
		t.Fatal("discarded reserved token was used later")
	}
}

func TestGrantReserveReplacesPreviousReservation(t *testing.T) {
	next := "first"
	grant := &Grant{
		acquire: func() string {
			token := next
			next = ""
			return token
		},
		baseEnv: func() []string { return []string{"PATH=/usr/bin"} },
	}
	grant.Reserve()
	next = "second"
	grant.Reserve()
	env := grant.Env()
	if got, ok := envValue(env, "XDG_ACTIVATION_TOKEN"); !ok || got != "second" {
		t.Fatalf("Env token = %q, %v; want second", got, ok)
	}
}

func TestTokenWithoutRunningAppIsEmpty(t *testing.T) {
	if token := Token(); token != "" {
		t.Fatalf("Token() = %q without a running MyGo app", token)
	}
}
