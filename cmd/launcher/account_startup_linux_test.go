// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/database"
)

func startupAccountsDB(t *testing.T, dataDir string) *database.DB {
	t.Helper()
	db, err := database.Open(t.Context(), database.Options{Path: filepath.Join(dataDir, database.FileName)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestStartLinuxPersistentAccountsReturnsImmediately(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	ready := make(chan *accounts.Store, 1)
	start := time.Now()
	startLinuxPersistentAccounts(context.Background(), func(context.Context) (*accounts.Store, error) {
		close(started)
		<-release
		return &accounts.Store{}, nil
	}, func(store *accounts.Store) {
		ready <- store
	}, nil)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("startup helper blocked caller for %v", elapsed)
	}
	<-started
	select {
	case <-ready:
		t.Fatal("ready callback ran before the backend finished initializing")
	default:
	}
	close(release)
	select {
	case store := <-ready:
		if store == nil {
			t.Fatal("ready callback received nil store")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ready callback did not run after initialization")
	}
}

func TestStartLinuxPersistentAccountsDropsResultAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan struct{})
	startLinuxPersistentAccounts(ctx, func(ctx context.Context) (*accounts.Store, error) {
		close(started)
		<-ctx.Done()
		close(done)
		return &accounts.Store{}, nil
	}, func(*accounts.Store) {
		t.Error("ready callback ran after cancellation")
	}, nil)
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("background account initializer ignored cancellation")
	}
	time.Sleep(20 * time.Millisecond)
}

func TestOpenLinuxPersistentAccountsAbortsHangingBitwardenCLI(t *testing.T) {
	binDir := t.TempDir()
	bw := filepath.Join(binDir, "bw")
	if err := os.WriteFile(bw, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("BW_SESSION", "")
	dataDir := t.TempDir()
	db := startupAccountsDB(t, dataDir)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	store, err := openLinuxPersistentAccounts(ctx, db, dataDir, accounts.BackendBitwarden, nil, nil)
	if err != nil {
		t.Fatalf("hanging Bitwarden init returned %v", err)
	}
	if store != nil {
		t.Fatal("hanging Bitwarden init returned a persistent store")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hanging Bitwarden CLI delayed initialization for %v", elapsed)
	}
}

func TestOpenLinuxPersistentAccountsAbortsHangingSecretService(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "bus")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	conns := make(chan net.Conn, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns <- conn
		}
	}()
	defer func() {
		_ = listener.Close()
		for {
			select {
			case conn := <-conns:
				_ = conn.Close()
			default:
				return
			}
		}
	}()
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+socket)
	dataDir := t.TempDir()
	db := startupAccountsDB(t, dataDir)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	store, err := openLinuxPersistentAccounts(ctx, db, dataDir, accounts.BackendSecretService, nil, nil)
	if err != nil {
		t.Fatalf("hanging Secret Service init returned %v", err)
	}
	if store != nil {
		t.Fatal("hanging Secret Service init returned a persistent store")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hanging Secret Service delayed initialization for %v", elapsed)
	}
}

func TestLinuxAccountSessionUpgradesFromMemoryToPersistent(t *testing.T) {
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	if session.StorageKind() != "memory" {
		t.Fatalf("initial storage kind = %q", session.StorageKind())
	}
	if list, last, err := session.ListBasic(context.Background()); err != nil || len(list) != 0 || last != "" {
		t.Fatalf("initial memory list = %+v %q %v", list, last, err)
	}

	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(context.Background(), dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	saved, err := store.Save(accounts.Account{Label: "持久化账号"}, accounts.Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   "uid-1",
		ChannelToken: "token-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	session.upgrade(store)
	if session.StorageKind() != "secret-service" {
		t.Fatalf("upgraded storage kind = %q", session.StorageKind())
	}
	list, last, err := session.ListBasic(context.Background())
	if err != nil || len(list) != 1 || list[0].ID != saved.ID || list[0].Label != "持久化账号" || last != saved.ID {
		t.Fatalf("upgraded list = %+v %q %v", list, last, err)
	}
	if strings.TrimSpace(session.StorageKind()) == "" {
		t.Fatal("upgraded storage kind is empty")
	}
}
