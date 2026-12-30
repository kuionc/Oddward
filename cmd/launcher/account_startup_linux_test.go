// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/cnlogin/session"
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

func TestLinuxAccountEmptyUpgradeSkipsFileLock(t *testing.T) {
	dir := t.TempDir()
	_, store := openPersistentAccountStoreForTest(t, dir)
	lock, err := database.AcquireLock(t.Context(), filepath.Join(dir, "accounts", "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	s := newLinuxAccountSession(accounts.NewMemoryStore())
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := s.upgrade(ctx, store); err != nil || ctx.Err() != nil {
		t.Fatalf("空账号升级等待文件锁 %v, %v", err, ctx.Err())
	}
}

func TestLinuxMemoryNoticeKeepsSessionInMemory(t *testing.T) {
	_, store := openPersistentAccountStoreForTest(t, t.TempDir())
	s := newLinuxAccountSession(accounts.NewMemoryStore())
	if ack, err := s.NoticeAcknowledged(session.NoticeRevision); err != nil || ack {
		t.Fatalf("首次告知 %v, %v", ack, err)
	}
	if err := s.upgrade(t.Context(), store); !errors.Is(err, errMemorySessionSelected) {
		t.Fatalf("显示告知后切换了后端 %v", err)
	}
	if err := s.AcceptNotice(session.NoticeRevision); err != nil {
		t.Fatal(err)
	}
	id := commitMemoryAccount(t, s, "临时账号", "uid-1", "token-1")
	if err := s.upgrade(t.Context(), store); !errors.Is(err, errMemorySessionSelected) {
		t.Fatalf("接受告知后切换了后端 %v", err)
	}
	if list, _, err := store.ListBasic(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("内存模式持久化了 %d 个账号 %v", len(list), err)
	}
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Unlock(id); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("删除后仍可读取账号 %v", err)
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
	session.upgrade(t.Context(), store)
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

func TestLinuxAccountSessionUpgradeDuringPreparedSaveKeepsAccount(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	secret := accounts.Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   "uid-upgrade",
		ChannelToken: "token-upgrade",
	}
	pending, err := session.Prepare(accounts.Account{Label: "初始化账号"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	secret.Wipe()

	dir := t.TempDir()
	protector := newTestProtector(t)
	store, closeFn, err := openLinuxAccounts(ctx, dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.upgrade(t.Context(), store); err != nil {
		closeFn()
		t.Fatal(err)
	}
	if err := pending.Commit(); err != nil {
		closeFn()
		t.Fatalf("commit prepared save after upgrade: %v", err)
	}
	if err := session.SetLast(pending.Account().ID); err != nil {
		closeFn()
		t.Fatalf("SetLast after commit: %v", err)
	}
	list, last, err := session.ListBasic(ctx)
	if err != nil || len(list) != 1 || list[0].ID != pending.Account().ID || list[0].Label != "初始化账号" || last != list[0].ID {
		closeFn()
		t.Fatalf("upgraded active store list = %+v last=%q id=%q err=%v", list, last, pending.Account().ID, err)
	}
	closeFn()

	reopened, closeReopened, err := openLinuxAccounts(ctx, dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	defer closeReopened()
	reopenedList, reopenedLast, err := reopened.ListBasic(ctx)
	if err != nil || len(reopenedList) != 1 || reopenedList[0].Label != "初始化账号" || reopenedLast != reopenedList[0].ID {
		t.Fatalf("persisted upgrade list = %+v last=%q err=%v", reopenedList, reopenedLast, err)
	}
}

func TestLinuxAccountSessionUpgradeMigratesMemoryCommit(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	secret := accounts.Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   "uid-memory",
		ChannelToken: "token-memory",
	}
	pending, err := session.Prepare(accounts.Account{Label: "内存账号"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	secret.Wipe()
	if err := pending.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := session.SetLast(pending.Account().ID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	protector := newTestProtector(t)
	store, closeFn, err := openLinuxAccounts(ctx, dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.upgrade(t.Context(), store); err != nil {
		closeFn()
		t.Fatal(err)
	}
	list, last, err := session.ListBasic(ctx)
	if err != nil || len(list) != 1 || list[0].Label != "内存账号" || last != list[0].ID {
		closeFn()
		t.Fatalf("upgraded list after memory commit = %+v last=%q err=%v", list, last, err)
	}
	closeFn()
	reopened, closeReopened, err := openLinuxAccounts(ctx, dir, protector)
	if err != nil {
		t.Fatal(err)
	}
	defer closeReopened()
	reopenedList, _, err := reopened.ListBasic(ctx)
	if err != nil || len(reopenedList) != 1 || reopenedList[0].Label != "内存账号" {
		t.Fatalf("persisted migrated memory account = %+v err=%v", reopenedList, err)
	}
}

type faultPending struct {
	accounts.Pending
	commitErr error
}

func (p *faultPending) Commit() error {
	if p.commitErr != nil {
		return p.commitErr
	}
	return p.Pending.Commit()
}

type faultAccountStore struct {
	*accounts.Store
	prepareCount int
	failCommitAt int
	setLastErr   error
	removeErr    error
	removed      []string
}

func (s *faultAccountStore) Prepare(a accounts.Account, sec accounts.Secret) (accounts.Pending, error) {
	pending, err := s.Store.Prepare(a, sec)
	if err != nil {
		return nil, err
	}
	s.prepareCount++
	if s.failCommitAt > 0 && s.prepareCount == s.failCommitAt {
		return &faultPending{Pending: pending, commitErr: errors.New("injected commit failure")}, nil
	}
	return pending, nil
}

func (s *faultAccountStore) SetLast(id string) error {
	if s.setLastErr != nil {
		return s.setLastErr
	}
	return s.Store.SetLast(id)
}

func (s *faultAccountStore) Remove(id string) error {
	s.removed = append(s.removed, id)
	if s.removeErr != nil {
		return s.removeErr
	}
	return s.Store.Remove(id)
}

func (s *faultAccountStore) MigrateAccounts(ctx context.Context, entries []accounts.MigrationAccount, last string) (map[string]string, error) {
	if s.failCommitAt > 0 {
		return nil, errors.New("injected commit failure")
	}
	if s.setLastErr != nil {
		if s.removeErr != nil {
			return nil, errors.Join(s.setLastErr, s.removeErr)
		}
		return nil, s.setLastErr
	}
	return s.Store.MigrateAccounts(ctx, entries, last)
}

func commitMemoryAccount(t *testing.T, session *linuxAccountSession, label, uid, token string) string {
	t.Helper()
	pending, err := session.Prepare(accounts.Account{Label: label}, accounts.Secret{
		DeviceID:     "0123456789abcdef0123456789abcdef",
		ChannelUID:   uid,
		ChannelToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pending.Commit(); err != nil {
		t.Fatal(err)
	}
	return pending.Account().ID
}

func TestLinuxAccountSessionUpgradeResolvesOldMemoryIDs(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	oldID := commitMemoryAccount(t, session, "旧ID账号", "uid-old-id", "token-old-id")
	if err := session.SetLast(oldID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(ctx, dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	if err := session.upgrade(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	list, last, err := session.ListBasic(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("upgraded list = %+v last=%q err=%v", list, last, err)
	}
	newID := list[0].ID
	if last != newID {
		t.Fatalf("upgraded last = %q, want %q", last, newID)
	}
	secret, err := session.Unlock(oldID)
	if err != nil || secret.ChannelUID != "uid-old-id" || secret.ChannelToken != "token-old-id" {
		t.Fatalf("Unlock(oldID) = %+v err=%v", secret, err)
	}
	if err := session.SetLast(oldID); err != nil {
		t.Fatalf("SetLast(oldID): %v", err)
	}
	if _, last, err = session.ListBasic(ctx); err != nil || last != newID {
		t.Fatalf("last after SetLast(oldID) = %q err=%v, want %q", last, err, newID)
	}
	if err := session.Rename(oldID, "改名账号"); err != nil {
		t.Fatalf("Rename(oldID): %v", err)
	}
	if list, _, err = session.ListBasic(ctx); err != nil || len(list) != 1 || list[0].Label != "改名账号" {
		t.Fatalf("list after Rename(oldID) = %+v err=%v", list, err)
	}
	if err := session.Remove(oldID); err != nil {
		t.Fatalf("Remove(oldID): %v", err)
	}
	if list, _, err = session.ListBasic(ctx); err != nil || len(list) != 0 {
		t.Fatalf("list after Remove(oldID) = %+v err=%v", list, err)
	}
}

func TestLinuxAccountSessionUpgradeCommitFailureRollsBackAndKeepsMemory(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	firstID := commitMemoryAccount(t, session, "账号一", "uid-first", "token-first")
	secondID := commitMemoryAccount(t, session, "账号二", "uid-second", "token-second")
	if err := session.SetLast(secondID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(ctx, dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	faults := &faultAccountStore{Store: store, failCommitAt: 2}
	if err := session.upgrade(t.Context(), faults); err == nil {
		t.Fatal("upgrade succeeded despite second commit failure")
	}
	if session.StorageKind() != "memory" {
		t.Fatalf("storage kind after failed upgrade = %q, want memory", session.StorageKind())
	}
	persistentList, persistentLast, err := store.ListBasic(ctx)
	if err != nil || len(persistentList) != 0 || persistentLast != "" {
		t.Fatalf("failed migration left persistent accounts: %+v last=%q err=%v", persistentList, persistentLast, err)
	}
	memoryList, memoryLast, err := session.ListBasic(ctx)
	if err != nil || len(memoryList) != 2 || memoryLast != secondID {
		t.Fatalf("memory session damaged after failed upgrade: %+v last=%q err=%v", memoryList, memoryLast, err)
	}
	for _, id := range []string{firstID, secondID} {
		if _, err := session.Unlock(id); err != nil {
			t.Fatalf("memory Unlock(%s) after failed upgrade: %v", id, err)
		}
	}
	// A later clean upgrade must succeed from the untouched memory store.
	faults.failCommitAt = 0
	if err := session.upgrade(t.Context(), faults); err != nil {
		t.Fatalf("retry upgrade failed: %v", err)
	}
	if session.StorageKind() != "secret-service" {
		t.Fatalf("storage kind after retry = %q", session.StorageKind())
	}
	persistentList, persistentLast, err = store.ListBasic(ctx)
	if err != nil || len(persistentList) != 2 || persistentLast == "" {
		t.Fatalf("retried upgrade persistent list = %+v last=%q err=%v", persistentList, persistentLast, err)
	}
}

func TestLinuxAccountSessionUpgradeSetLastFailureLeavesNoPartialMigration(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	oldID := commitMemoryAccount(t, session, "置顶账号", "uid-last", "token-last")
	if err := session.SetLast(oldID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(ctx, dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	setLastErr := errors.New("injected setlast failure")
	faults := &faultAccountStore{Store: store, setLastErr: setLastErr}
	err = session.upgrade(t.Context(), faults)
	if !errors.Is(err, setLastErr) {
		t.Fatalf("upgrade error = %v, want setlast failure", err)
	}
	if session.StorageKind() != "memory" {
		t.Fatalf("storage kind after SetLast failure = %q, want memory", session.StorageKind())
	}
	persistentList, persistentLast, listErr := store.ListBasic(ctx)
	if listErr != nil || len(persistentList) != 0 || persistentLast != "" {
		t.Fatalf("SetLast failure left partial persistent data: %+v last=%q err=%v", persistentList, persistentLast, listErr)
	}
	memoryList, memoryLast, listErr := session.ListBasic(ctx)
	if listErr != nil || len(memoryList) != 1 || memoryLast != oldID || memoryList[0].ID != oldID {
		t.Fatalf("memory session damaged after SetLast failure: %+v last=%q err=%v", memoryList, memoryLast, listErr)
	}
	if _, err := session.Unlock(oldID); err != nil {
		t.Fatalf("memory Unlock after SetLast failure: %v", err)
	}
}

func TestLinuxAccountSessionUpgradeCleanupFailureDoesNotMaskOriginalError(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	oldID := commitMemoryAccount(t, session, "清理失败账号", "uid-cleanup", "token-cleanup")
	if err := session.SetLast(oldID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(ctx, dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	setLastErr := errors.New("injected setlast failure")
	removeErr := errors.New("injected cleanup failure")
	faults := &faultAccountStore{Store: store, setLastErr: setLastErr, removeErr: removeErr}
	err = session.upgrade(t.Context(), faults)
	if !errors.Is(err, setLastErr) {
		t.Fatalf("upgrade error %v does not preserve original failure", err)
	}
	if !errors.Is(err, removeErr) {
		t.Fatalf("upgrade error %v does not report cleanup failure", err)
	}
	if session.StorageKind() != "memory" {
		t.Fatalf("storage kind after cleanup failure = %q, want memory", session.StorageKind())
	}
}

func openPersistentAccountStoreForTest(t *testing.T, dataDir string) (*database.DB, *accounts.Store) {
	t.Helper()
	db := startupAccountsDB(t, dataDir)
	store, err := accounts.Open(db, filepath.Join(dataDir, "accounts"), newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ImportLegacy(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db, store
}

func TestLinuxAccountSessionUpgradeFailurePreservesExistingAccountAndRetries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trigger string
	}{
		{
			name: "second account commit",
			trigger: `CREATE TRIGGER inject_migration_failure
				BEFORE INSERT ON accounts
				WHEN NEW.label = '账号二'
				BEGIN SELECT RAISE(ABORT, 'injected migration failure'); END;`,
		},
		{
			name: "last update",
			trigger: `CREATE TRIGGER inject_migration_failure
				BEFORE UPDATE OF last_account ON account_state
				BEGIN SELECT RAISE(ABORT, 'injected last failure'); END;`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			db, store := openPersistentAccountStoreForTest(t, dir)
			persistentSecret := accounts.Secret{
				DeviceID:     "0123456789abcdef0123456789abcdef",
				ChannelUID:   "uid-shared",
				ChannelToken: "token-persistent-old",
			}
			existing, err := store.Save(accounts.Account{Label: "原标签"}, persistentSecret)
			if err != nil {
				t.Fatal(err)
			}
			grant := accounts.TajiduoGrant{
				DeviceID:     "ABCDEF0123456789ABCDEF0123456789",
				CenterUID:    "center-old",
				RefreshToken: "refresh-old",
				LaohuUserID:  "uid-shared",
				RoleID:       "role-old",
			}
			if err := store.LinkTajiduo(existing.ID, grant); err != nil {
				t.Fatal(err)
			}
			if err := store.SetLast(existing.ID); err != nil {
				t.Fatal(err)
			}
			var originalRecord []byte
			if err := db.QueryRow(ctx, `SELECT record FROM accounts WHERE id = ?`, existing.ID).Scan(&originalRecord); err != nil {
				t.Fatal(err)
			}
			var originalAttachment []byte
			if err := db.QueryRow(ctx, `SELECT file FROM account_tajiduo WHERE account_id = ?`, existing.ID).Scan(&originalAttachment); err != nil {
				t.Fatal(err)
			}

			session := newLinuxAccountSession(accounts.NewMemoryStore())
			memorySharedID := commitMemoryAccount(t, session, "内存同名", "uid-shared", "token-memory-shared")
			memorySecondID := commitMemoryAccount(t, session, "账号二", "uid-second-memory", "token-memory-second")
			if err := session.SetLast(memorySecondID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, tc.trigger); err != nil {
				t.Fatal(err)
			}
			if err := session.upgrade(t.Context(), store); err == nil {
				t.Fatal("upgrade succeeded despite injected failure")
			}
			if session.StorageKind() != "memory" {
				t.Fatalf("storage kind after failed upgrade = %q, want memory", session.StorageKind())
			}
			persistentList, persistentLast, err := store.ListBasic(ctx)
			if err != nil || len(persistentList) != 1 || persistentList[0].ID != existing.ID ||
				persistentList[0].Label != "原标签" || persistentLast != existing.ID {
				t.Fatalf("persistent state changed after failed upgrade: %+v last=%q err=%v", persistentList, persistentLast, err)
			}
			var recordAfter []byte
			if err := db.QueryRow(ctx, `SELECT record FROM accounts WHERE id = ?`, existing.ID).Scan(&recordAfter); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(recordAfter, originalRecord) {
				t.Fatal("existing account ciphertext changed after failed upgrade")
			}
			var attachmentAfter []byte
			if err := db.QueryRow(ctx, `SELECT file FROM account_tajiduo WHERE account_id = ?`, existing.ID).Scan(&attachmentAfter); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(attachmentAfter, originalAttachment) {
				t.Fatal("existing Tajiduo attachment changed after failed upgrade")
			}
			if secret, err := store.Unlock(existing.ID); err != nil || secret.ChannelToken != persistentSecret.ChannelToken {
				t.Fatalf("persistent Unlock after failed upgrade = %+v err=%v", secret, err)
			}
			if got, err := store.UnlockTajiduo(existing.ID); err != nil || got != grant {
				t.Fatalf("persistent Tajiduo after failed upgrade = %+v err=%v", got, err)
			}
			memoryList, memoryLast, err := session.ListBasic(ctx)
			if err != nil || len(memoryList) != 2 || memoryLast != memorySecondID {
				t.Fatalf("memory session damaged after failed upgrade: %+v last=%q err=%v", memoryList, memoryLast, err)
			}
			if secret, err := session.Unlock(memorySharedID); err != nil || secret.ChannelToken != "token-memory-shared" {
				t.Fatalf("memory Unlock(shared) after failed upgrade = %+v err=%v", secret, err)
			}
			if secret, err := session.Unlock(memorySecondID); err != nil || secret.ChannelToken != "token-memory-second" {
				t.Fatalf("memory Unlock(second) after failed upgrade = %+v err=%v", secret, err)
			}

			if _, err := db.Exec(ctx, `DROP TRIGGER inject_migration_failure`); err != nil {
				t.Fatal(err)
			}
			if err := session.upgrade(t.Context(), store); err != nil {
				t.Fatalf("retry upgrade failed: %v", err)
			}
			if session.StorageKind() != "secret-service" {
				t.Fatalf("storage kind after retry = %q", session.StorageKind())
			}
			persistentList, persistentLast, err = store.ListBasic(ctx)
			if err != nil || len(persistentList) != 2 {
				t.Fatalf("retried upgrade persistent list = %+v last=%q err=%v", persistentList, persistentLast, err)
			}
			secondPersistentID := persistentLast
			foundShared := false
			for _, a := range persistentList {
				if a.ID == existing.ID {
					foundShared = a.Label == "原标签"
				}
				if a.ID == secondPersistentID && a.Label != "账号二" {
					t.Fatalf("second migrated label = %q, want 账号二", a.Label)
				}
			}
			if !foundShared {
				t.Fatalf("existing account lost its id or label after retry: %+v", persistentList)
			}
			if secret, err := session.Unlock(memorySharedID); err != nil || secret.ChannelToken != "token-memory-shared" {
				t.Fatalf("Unlock(old shared id) after retry = %+v err=%v", secret, err)
			}
			if secret, err := store.Unlock(existing.ID); err != nil || secret.ChannelToken != "token-memory-shared" {
				t.Fatalf("Unlock(existing id) after retry = %+v err=%v", secret, err)
			}
			if got, err := store.UnlockTajiduo(existing.ID); err != nil || got != grant {
				t.Fatalf("Tajiduo after retry = %+v err=%v", got, err)
			}
			if secret, err := session.Unlock(memorySecondID); err != nil || secret.ChannelToken != "token-memory-second" {
				t.Fatalf("Unlock(old second id) after retry = %+v err=%v", secret, err)
			}
			if persistentLast == "" || persistentLast == existing.ID {
				t.Fatalf("retried upgrade last = %q, want migrated second account", persistentLast)
			}
			_ = memorySecondID
		})
	}
}

func TestLinuxAccountSessionUpgradeWaitsForResolvedOperation(t *testing.T) {
	ctx := context.Background()
	session := newLinuxAccountSession(accounts.NewMemoryStore())
	oldID := commitMemoryAccount(t, session, "并发账号", "uid-race", "token-race")
	if err := session.SetLast(oldID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, closeFn, err := openLinuxAccounts(ctx, dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	session.resolveHook = func(string) {
		once.Do(func() { close(entered) })
		<-release
	}
	renameDone := make(chan error, 1)
	go func() { renameDone <- session.Rename(oldID, "并发改名") }()
	<-entered

	upgradeDone := make(chan error, 1)
	go func() { upgradeDone <- session.upgrade(t.Context(), store) }()
	select {
	case err := <-upgradeDone:
		t.Fatalf("upgrade completed while a resolved operation still held the old store: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-renameDone; err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := <-upgradeDone; err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if session.StorageKind() != "secret-service" {
		t.Fatalf("storage kind after upgrade = %q", session.StorageKind())
	}
	list, last, err := store.ListBasic(ctx)
	if err != nil || len(list) != 1 || list[0].Label != "并发改名" || last != list[0].ID {
		t.Fatalf("persistent state after concurrent rename and upgrade = %+v last=%q err=%v", list, last, err)
	}
	if secret, err := session.Unlock(oldID); err != nil || secret.ChannelToken != "token-race" {
		t.Fatalf("Unlock(oldID) after upgrade = %+v err=%v", secret, err)
	}
	if err := session.SetLast(oldID); err != nil {
		t.Fatalf("SetLast(oldID) after upgrade: %v", err)
	}
	if _, last, err = store.ListBasic(ctx); err != nil || last != list[0].ID {
		t.Fatalf("last after SetLast(oldID) = %q err=%v, want %q", last, err, list[0].ID)
	}
}
