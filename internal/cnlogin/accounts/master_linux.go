// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

const masterKeySize = 32

// errKeyCancelled marks a dismissed unlock prompt. Auto selection stops and
// falls back to memory instead of asking the next backend for a second unlock.
var errKeyCancelled = errors.New("accounts: master key unlock cancelled")

// masterKeyBackend persists the random Oddward master key in a desktop secret
// store. Load reports found=false when the store is reachable but has no
// Oddward key yet.
type masterKeyBackend interface {
	Load(ctx context.Context) (key []byte, found bool, err error)
	Store(ctx context.Context, key []byte) error
	StorageKind() string
	ProtectionKind() string
}

// masterKeyProtector wraps every per-record data key with AES-256-GCM under a
// random 32-byte Oddward master key. The master key itself lives only in
// Secret Service or a single Bitwarden item; account ciphertext stays in the
// local SQLite database.
type masterKeyProtector struct {
	aead        cipher.AEAD
	kind        string
	storageKind string
}

func newMasterKeyProtector(key []byte, kind, storageKind string) (*masterKeyProtector, error) {
	if len(key) != masterKeySize {
		return nil, fmt.Errorf("accounts: master key has %d bytes", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &masterKeyProtector{aead: aead, kind: kind, storageKind: storageKind}, nil
}

func (p *masterKeyProtector) masterAAD() []byte {
	return []byte("oddward/cnlogin/accounts/master-key|" + p.kind)
}

// Protect wraps plain under the master key.
func (p *masterKeyProtector) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("accounts: master key protect: empty input")
	}
	nonce := make([]byte, gcmNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return p.aead.Seal(nonce, nonce, plain, p.masterAAD()), nil
}

// Unprotect unwraps a value produced by Protect.
func (p *masterKeyProtector) Unprotect(wrapped []byte) ([]byte, error) {
	if len(wrapped) < gcmNonceSize+gcmTagSize+1 {
		return nil, errors.New("accounts: master key unprotect: short input")
	}
	plain, err := p.aead.Open(nil, wrapped[:gcmNonceSize], wrapped[gcmNonceSize:], p.masterAAD())
	if err != nil {
		return nil, errors.New("accounts: master key unprotect: authentication failed")
	}
	return plain, nil
}

// ProtectionKind identifies this backend in records and keeps them distinct
// from Windows DPAPI records.
func (p *masterKeyProtector) ProtectionKind() string { return p.kind }

// StorageKind names the backend for the login notice.
func (p *masterKeyProtector) StorageKind() string { return p.storageKind }

// loadOrCreateMasterKey loads the key stored by backend, or generates and
// stores a fresh random key when the backend has none yet.
func loadOrCreateMasterKey(ctx context.Context, backend masterKeyBackend) ([]byte, error) {
	key, found, err := backend.Load(ctx)
	if err != nil {
		if errors.Is(err, ErrKeyUnavailable) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrKeyUnavailable, err)
	}
	if found {
		if len(key) != masterKeySize {
			wipeBytes(key)
			return nil, fmt.Errorf("accounts: %s master key has %d bytes, want %d", backend.StorageKind(), len(key), masterKeySize)
		}
		return key, nil
	}
	key = make([]byte, masterKeySize)
	if _, err := rand.Read(key); err != nil {
		wipeBytes(key)
		return nil, fmt.Errorf("accounts: generate master key: %w", err)
	}
	if err := backend.Store(ctx, key); err != nil {
		wipeBytes(key)
		if errors.Is(err, ErrKeyUnavailable) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: store master key: %v", ErrKeyUnavailable, err)
	}
	return key, nil
}

// backpack adapter so tests can plug a simple backend in.
type masterBackendFuncs struct {
	load    func(context.Context) ([]byte, bool, error)
	store   func(context.Context, []byte) error
	storage string
	kind    string
}

func (b masterBackendFuncs) Load(ctx context.Context) ([]byte, bool, error) {
	return b.load(ctx)
}
func (b masterBackendFuncs) Store(ctx context.Context, key []byte) error { return b.store(ctx, key) }
func (b masterBackendFuncs) StorageKind() string                         { return b.storage }
func (b masterBackendFuncs) ProtectionKind() string                      { return b.kind }

func newBackendProtector(ctx context.Context, backend masterKeyBackend) (*masterKeyProtector, error) {
	key, err := loadOrCreateMasterKey(ctx, backend)
	if err != nil {
		return nil, err
	}
	defer wipeBytes(key)
	return newMasterKeyProtector(key, backend.ProtectionKind(), backend.StorageKind())
}
