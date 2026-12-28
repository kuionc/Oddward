// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeBwScript = `#!/bin/sh
set -eu
st="$FAKE_BW_STATE"
mkdir -p "$st"
printf '%s\n' "ARGS:$*" >> "$st/calls.log"
printf '%s\n' "ENV:${BW_SESSION:-}" >> "$st/env.log"
cmd=${1:-}
case "$cmd" in
status)
  if [ -f "$st/auth" ]; then cat "$st/auth"; exit 0; fi
  if [ -f "$st/session" ] && [ "${BW_SESSION:-}" = "$(cat "$st/session")" ]; then
    printf '{"status":"unlocked"}\n'
  else
    printf '{"status":"locked"}\n'
  fi ;;
unlock)
  pw=''
  prev=''
  for a in "$@"; do
    if [ "$prev" = "--passwordfile" ]; then
      if [ "$a" = "/proc/self/fd/3" ]; then
        IFS= read -r pw <&3 || true
      else
        IFS= read -r pw < "$a" || true
      fi
    fi
    prev=$a
  done
  if [ "$pw" != "test-master-password" ]; then
    printf 'bad password\n' >&2
    exit 1
  fi
  printf 'unlock-token\n' > "$st/session"
  printf 'unlock-token\n' ;;
list)
  if [ ! -f "$st/session" ] || [ "${BW_SESSION:-}" != "$(cat "$st/session")" ]; then exit 1; fi
  if [ -f "$st/item.json" ]; then
    printf '[{"id":"item-1","name":"Oddward Accounts Master Key","type":2}]\n'
  else
    printf '[]\n'
  fi ;;
get)
  cat "$st/item.json" ;;
create)
  raw=$(cat)
  printf '%s' "$raw" | base64 -d > "$st/item.json"
  printf 'created\n' ;;
edit)
  raw=$(cat)
  printf '%s' "$raw" | base64 -d > "$st/item.json"
  printf 'edited\n' ;;
*) exit 2 ;;
esac
`

func writeFakeBw(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "bw")
	if err := os.WriteFile(script, []byte(fakeBwScript), 0o700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "state")
	t.Setenv("FAKE_BW_STATE", state)
	return script, state
}

func TestBitwardenUnlockUsesPromptPasswordFileAndStoresSingleItem(t *testing.T) {
	ctx := context.Background()
	script, state := writeFakeBw(t)
	t.Setenv("BW_SESSION", "")
	prompts := 0
	prompt := func(context.Context) (string, error) {
		prompts++
		return "test-master-password", nil
	}
	backend := newBitwardenBackend(script, prompt)
	key, found, err := backend.Load(ctx)
	if err != nil || found || key != nil {
		t.Fatalf("initial Load = %x, %v, %v", key, found, err)
	}
	if prompts != 1 {
		t.Fatalf("prompts = %d, want 1", prompts)
	}
	want := bytes.Repeat([]byte{0x5a}, masterKeySize)
	if err := backend.Store(ctx, want); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("Store prompted again: %d", prompts)
	}
	got, found, err := backend.Load(ctx)
	if err != nil || !found || !bytes.Equal(got, want) {
		t.Fatalf("Load after Store = %x, %v, %v", got, found, err)
	}
	rawItem, err := os.ReadFile(filepath.Join(state, "item.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rawItem, []byte(bitwardenNoteHeader)) || !bytes.Contains(rawItem, []byte(base64.StdEncoding.EncodeToString(want))) {
		t.Fatalf("stored Bitwarden item does not contain the encoded key: %s", rawItem)
	}
	calls, _ := os.ReadFile(filepath.Join(state, "calls.log"))
	envLog, _ := os.ReadFile(filepath.Join(state, "env.log"))
	secretText := base64.StdEncoding.EncodeToString(want)
	for _, blob := range [][]byte{calls, envLog} {
		for _, secret := range []string{"test-master-password", secretText} {
			if bytes.Contains(blob, []byte(secret)) {
				t.Fatalf("secret %q leaked to argv/environment log: %s", secret, blob)
			}
		}
	}
	if !strings.Contains(string(calls), "--passwordfile /proc/self/fd/3") {
		t.Fatalf("unlock did not use the pipe descriptor: %s", calls)
	}
	if !strings.Contains(string(calls), "create item") {
		t.Fatalf("create item was not called: %s", calls)
	}
}

func TestBitwardenReusesExistingSessionWithoutPrompt(t *testing.T) {
	ctx := context.Background()
	script, state := writeFakeBw(t)
	want := bytes.Repeat([]byte{0x6b}, masterKeySize)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "session"), []byte("existing-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	item := `{"id":"item-1","name":"Oddward Accounts Master Key","type":2,"notes":"` + bitwardenNoteHeader + `\n` + base64.StdEncoding.EncodeToString(want) + `"}`
	if err := os.WriteFile(filepath.Join(state, "item.json"), []byte(item), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BW_SESSION", "existing-session")
	backend := newBitwardenBackend(script, func(context.Context) (string, error) {
		t.Fatal("prompt called with a usable BW_SESSION")
		return "", nil
	})
	got, found, err := backend.Load(ctx)
	if err != nil || !found || !bytes.Equal(got, want) {
		t.Fatalf("Load with existing session = %x, %v, %v", got, found, err)
	}
	calls, _ := os.ReadFile(filepath.Join(state, "calls.log"))
	if strings.Contains(string(calls), "unlock") {
		t.Fatalf("reused session still called unlock: %s", calls)
	}
}

func TestBitwardenPromptCancelledFallsBackUnavailable(t *testing.T) {
	ctx := context.Background()
	script, _ := writeFakeBw(t)
	t.Setenv("BW_SESSION", "")
	backend := newBitwardenBackend(script, func(context.Context) (string, error) {
		return "", errors.New("user cancelled")
	})
	if _, _, err := backend.Load(ctx); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("cancelled prompt Load = %v, want ErrKeyUnavailable", err)
	}
	unauthScript, unauthState := writeFakeBw(t)
	if err := os.MkdirAll(unauthState, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unauthState, "auth"), []byte(`{"status":"unauthenticated"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backend = newBitwardenBackend(unauthScript, func(context.Context) (string, error) {
		t.Fatal("prompt called for unauthenticated CLI")
		return "", nil
	})
	if _, _, err := backend.Load(ctx); !errors.Is(err, ErrKeyUnavailable) || !strings.Contains(err.Error(), "bw login") {
		t.Fatalf("unauthenticated Load = %v", err)
	}
}

func TestBitwardenKeyEncodingRejectsTampering(t *testing.T) {
	key := bytes.Repeat([]byte{0x77}, masterKeySize)
	notes := encodeBitwardenKey(key)
	got, ok := decodeBitwardenKey(notes)
	if !ok || !bytes.Equal(got, key) {
		t.Fatalf("decode = %x, %v", got, ok)
	}
	if _, ok := decodeBitwardenKey("unrelated note"); ok {
		t.Fatal("unrelated note accepted")
	}
	fieldsItem := map[string]any{"fields": []any{map[string]any{"name": bitwardenFieldName, "value": base64.StdEncoding.EncodeToString(key)}}}
	if got, ok := extractBitwardenKey(fieldsItem); !ok || !bytes.Equal(got, key) {
		t.Fatalf("field key = %x, %v", got, ok)
	}
}

func TestBitwardenEditsExistingDamagedItem(t *testing.T) {
	ctx := context.Background()
	script, state := writeFakeBw(t)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "session"), []byte("existing-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	damaged := `{"id":"item-1","name":"Oddward Accounts Master Key","type":2,"notes":"damaged","favorite":true,"fields":[{"name":"keep","value":"x"}]}`
	if err := os.WriteFile(filepath.Join(state, "item.json"), []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BW_SESSION", "existing-session")
	backend := newBitwardenBackend(script, nil)
	want := bytes.Repeat([]byte{0x42}, masterKeySize)
	if err := backend.Store(ctx, want); err != nil {
		t.Fatal(err)
	}
	rawItem, err := os.ReadFile(filepath.Join(state, "item.json"))
	if err != nil {
		t.Fatal(err)
	}
	var item map[string]any
	if err := json.Unmarshal(rawItem, &item); err != nil {
		t.Fatal(err)
	}
	notes, _ := item["notes"].(string)
	got, ok := decodeBitwardenKey(notes)
	if !ok || !bytes.Equal(got, want) {
		t.Fatalf("edited notes did not contain the key: %s", notes)
	}
	if item["favorite"] != true {
		t.Fatalf("edit did not preserve unrelated item data: %s", rawItem)
	}
	calls, _ := os.ReadFile(filepath.Join(state, "calls.log"))
	if !strings.Contains(string(calls), "edit item item-1") {
		t.Fatalf("edit item was not called: %s", calls)
	}
}
