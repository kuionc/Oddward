// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package loginui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartUsesReplacedHelperEnvironment(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token")
	script := filepath.Join(dir, "helper.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s' \"${XDG_ACTIVATION_TOKEN-}\" > \"$TOKEN_LOG\"\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"TOKEN_LOG=" + tokenPath,
		"XDG_ACTIVATION_TOKEN=fresh-token",
	}
	sess, _ := Start(context.Background(), Config{Executable: script, Env: env}, Model{Screen: "notice"})
	if sess != nil {
		sess.Close()
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		token, err := os.ReadFile(tokenPath)
		if err == nil {
			if string(token) != "fresh-token" {
				t.Fatalf("helper token = %q, want fresh-token", token)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper did not record its environment: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
