// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/launcher/system"
)

type testProtector struct {
	aead cipher.AEAD
}

func newTestProtector(t *testing.T) *testProtector {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return &testProtector{aead: aead}
}

func (p *testProtector) Protect(plain []byte) ([]byte, error) {
	nonce := make([]byte, p.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return p.aead.Seal(nonce, nonce, plain, []byte("oddward-test")), nil
}

func (p *testProtector) Unprotect(wrapped []byte) ([]byte, error) {
	n := p.aead.NonceSize()
	if len(wrapped) < n {
		return nil, errors.New("short input")
	}
	return p.aead.Open(nil, wrapped[:n], wrapped[n:], []byte("oddward-test"))
}

func (p *testProtector) StorageKind() string    { return "secret-service" }
func (p *testProtector) ProtectionKind() string { return "SecretService-AES256GCM-v1" }

func TestOpenLinuxAccountsPersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	p := newTestProtector(t)
	store, closeFn, err := openLinuxAccounts(ctx, dir, p)
	if err != nil {
		t.Fatal(err)
	}
	secret := accounts.Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   "uid-1",
		ChannelToken: "token-1",
	}
	saved, err := store.Save(accounts.Account{Label: "测试账号"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	closeFn()

	store, closeFn, err = openLinuxAccounts(ctx, dir, p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	list, last, err := store.ListBasic(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != saved.ID || list[0].Label != "测试账号" || last != saved.ID {
		t.Fatalf("reopened accounts = %+v, last %q", list, last)
	}
	got, err := store.Unlock(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != secret {
		t.Fatalf("unlocked secret = %+v", got)
	}
	dbInfo, err := os.Lstat(filepath.Join(dir, "oddward.db"))
	if err != nil {
		t.Fatal(err)
	}
	if dbInfo.Mode().Perm() != 0o600 {
		t.Fatalf("database mode = %o, want 600", dbInfo.Mode().Perm())
	}
}

func TestOpenLinuxAccountsRejectsSymlinkedDataDir(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "data")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, closeFn, err := openLinuxAccounts(context.Background(), link, newTestProtector(t)); err == nil {
		closeFn()
		t.Fatal("openLinuxAccounts accepted a symlinked data directory")
	}
	if _, err := os.Stat(filepath.Join(real, "oddward.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database was created through the symlink: %v", err)
	}
}

func TestPasswordPromptForMissingExecutable(t *testing.T) {
	if passwordPromptFor("") != nil {
		t.Fatal("empty executable returned a prompt")
	}
	if passwordPromptFor("   ") != nil {
		t.Fatal("blank executable returned a prompt")
	}
}

func TestLinuxManagedBackendLocateNormalizesSelections(t *testing.T) {
	root := filepath.Join(t.TempDir(), "prefix", "drive_c", "Neverness To Everness")
	bin := filepath.Join(root, "fhd", "Client", "WindowsNoEditor", "HT", "Binaries", "Win64")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bin, "HTGame.exe"), "game")
	write(filepath.Join(bin, "GameLauncher.config"), "C:/Neverness To Everness/NTELauncher/WPGameClientSDK_64.dll\n")
	write(filepath.Join(root, "NTELauncher", "NTEGame.exe"), "launcher")
	write(filepath.Join(root, "NTELauncher", "Config", "Config.ini"), "[General]\nOneAppId=1289\n")
	write(filepath.Join(root, "NTELauncher", "WPGameClientSDK_64.dll"), "bridge")

	backend := &linuxManagedBackend{}
	selections := []string{
		root,
		filepath.Join(root, "fhd"),
		filepath.Join(root, "fhd", "Client"),
		filepath.Join(root, "fhd", "Client", "WindowsNoEditor"),
		filepath.Join(bin, "HTGame.exe"),
	}
	for _, selected := range selections {
		got, err := backend.Locate(context.Background(), selected)
		if err != nil {
			t.Fatalf("Locate(%q) error: %v", selected, err)
		}
		if got != root {
			t.Fatalf("Locate(%q) = %q, want %q", selected, got, root)
		}
	}
}

func TestLinuxLaunchPlanRequiresGuardWithoutDownloads(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	guard := &system.LaunchGuard{}
	plan := linuxGamePlan{root: t.TempDir(), launchGuard: guard}
	if session, err := plan.Start(context.Background()); err == nil || session != nil {
		t.Fatalf("Start without database/guard = %v, %v; want blocked", session, err)
	}
	backend := &linuxManagedBackend{accounts: accounts.NewMemoryStore()}
	if _, err := backend.Prepare(context.Background(), t.TempDir(), nil); err == nil {
		t.Fatal("Prepare without downloads or launch guard succeeded")
	}
}
