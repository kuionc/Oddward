// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestMasterKeyProtectorRoundTripAndDomain(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, masterKeySize)
	p, err := newMasterKeyProtector(key, protectionKindSecretService, "secret-service")
	if err != nil {
		t.Fatal(err)
	}
	if p.ProtectionKind() != protectionKindSecretService || p.StorageKind() != "secret-service" {
		t.Fatalf("kinds = %q/%q", p.ProtectionKind(), p.StorageKind())
	}
	plain := []byte("wrapped-data-key-material")
	wrapped, err := p.Protect(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(wrapped, plain) {
		t.Fatal("wrapped output contains plaintext")
	}
	back, err := p.Unprotect(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(back, plain) {
		t.Fatalf("Unprotect = %x, want %x", back, plain)
	}
	other, _ := newMasterKeyProtector(bytes.Repeat([]byte{0x24}, masterKeySize), protectionKindSecretService, "secret-service")
	if _, err := other.Unprotect(wrapped); err == nil {
		t.Fatal("different master key unwrapped ciphertext")
	}
	// The same key under another protection domain must not unwrap either.
	bitwarden, _ := newMasterKeyProtector(key, protectionKindBitwarden, "bitwarden")
	if _, err := bitwarden.Unprotect(wrapped); err == nil {
		t.Fatal("protection kind is not bound in AAD")
	}
	if _, err := newMasterKeyProtector(key[:16], protectionKindSecretService, "secret-service"); err == nil {
		t.Fatal("short master key accepted")
	}
}

func TestLoadOrCreateMasterKeyPersistsOnce(t *testing.T) {
	ctx := context.Background()
	var stored []byte
	backend := masterBackendFuncs{
		storage: "fake",
		kind:    "Fake-v1",
		load: func(context.Context) ([]byte, bool, error) {
			if stored == nil {
				return nil, false, nil
			}
			return append([]byte(nil), stored...), true, nil
		},
		store: func(_ context.Context, key []byte) error {
			stored = append([]byte(nil), key...)
			return nil
		},
	}
	first, err := loadOrCreateMasterKey(ctx, backend)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != masterKeySize || stored == nil || !bytes.Equal(first, stored) {
		t.Fatalf("created key was not stored: %x vs %x", first, stored)
	}
	second, err := loadOrCreateMasterKey(ctx, backend)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("second load generated a different key")
	}
}

func TestLoadOrCreateMasterKeyWrapsBackendFailures(t *testing.T) {
	ctx := context.Background()
	backend := masterBackendFuncs{
		storage: "fake",
		kind:    "Fake-v1",
		load: func(context.Context) ([]byte, bool, error) {
			return nil, false, errors.New("service down")
		},
		store: func(context.Context, []byte) error { return nil },
	}
	if _, err := loadOrCreateMasterKey(ctx, backend); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("load failure = %v, want ErrKeyUnavailable", err)
	}
	// A backend that stores an unusable key is rejected instead of silently
	// producing a key nothing else can use.
	backend.load = func(context.Context) ([]byte, bool, error) {
		return []byte("short"), true, nil
	}
	if _, err := loadOrCreateMasterKey(ctx, backend); err == nil || errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("short stored key = %v, want a non-unavailable error", err)
	}
}
