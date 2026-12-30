// SPDX-License-Identifier: GPL-3.0-or-later

package accounts

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
)

type seededDuplicate struct {
	oldID     string
	obsolete  string
	oldRecord []byte
	obsRecord []byte
	oldTjd    []byte
	obsTjd    []byte
	grant     TajiduoGrant
}

func seedDuplicateAccounts(t *testing.T, s *Store, secret Secret) seededDuplicate {
	t.Helper()
	oldID := strings.Repeat("a", 32)
	obsoleteID := strings.Repeat("b", 32)
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ids := []string{oldID, obsoleteID}
	records := make([][]byte, 2)
	attachments := make([][]byte, 2)
	grant := TajiduoGrant{
		DeviceID:     fmt.Sprintf("%032X", 0xABC0),
		CenterUID:    "center-dup",
		RefreshToken: "refresh-dup",
		LaohuUserID:  secret.ChannelUID,
		RoleID:       "role-dup",
	}
	for i, id := range ids {
		label := "重复账号"
		if i == 1 {
			label = "重复账号B"
		}
		savedAt := base.Add(time.Duration(i) * time.Second)
		raw, err := s.sealNew(Account{ID: id, Label: label, SavedAt: savedAt}, "", secret)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(t.Context(), `
			INSERT INTO accounts(id, label, identity_key, saved_at, protection, record, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?)`,
			id, label, keylessIdentity(id), database.Stamp(savedAt), s.protection, raw,
			database.Stamp(savedAt)); err != nil {
			t.Fatal(err)
		}
		tjd, err := s.sealTajiduo(id, grant)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(t.Context(), `
			INSERT INTO account_tajiduo(account_id, center_uid, file, updated_at)
			VALUES(?, ?, ?, ?)`,
			id, grant.CenterUID, tjd, database.Stamp(savedAt)); err != nil {
			t.Fatal(err)
		}
		records[i] = raw
		attachments[i] = tjd
	}
	return seededDuplicate{
		oldID:     oldID,
		obsolete:  obsoleteID,
		oldRecord: records[0],
		obsRecord: records[1],
		oldTjd:    attachments[0],
		obsTjd:    attachments[1],
		grant:     grant,
	}
}

func readAccountRaw(t *testing.T, s *Store, id string) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(t.Context(), `SELECT record FROM accounts WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("read account %s: %v", id, err)
	}
	return raw
}

func readAttachmentRaw(t *testing.T, s *Store, id string) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(t.Context(), `SELECT file FROM account_tajiduo WHERE account_id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("read attachment %s: %v", id, err)
	}
	return raw
}

func assertDuplicatesIntact(t *testing.T, s *Store, seeded seededDuplicate) {
	t.Helper()
	if n := countRows(t, s, `SELECT count(*) FROM accounts`); n != 2 {
		t.Fatalf("accounts rows after rollback = %d, want 2", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM account_tajiduo`); n != 2 {
		t.Fatalf("attachment rows after rollback = %d, want 2", n)
	}
	if got := readAccountRaw(t, s, seeded.oldID); !bytes.Equal(got, seeded.oldRecord) {
		t.Fatal("kept account ciphertext changed after rollback")
	}
	if got := readAccountRaw(t, s, seeded.obsolete); !bytes.Equal(got, seeded.obsRecord) {
		t.Fatal("obsolete account ciphertext changed after rollback")
	}
	if got := readAttachmentRaw(t, s, seeded.oldID); !bytes.Equal(got, seeded.oldTjd) {
		t.Fatal("kept attachment changed after rollback")
	}
	if got := readAttachmentRaw(t, s, seeded.obsolete); !bytes.Equal(got, seeded.obsTjd) {
		t.Fatal("obsolete attachment changed after rollback")
	}
}

func TestMigrateAccountsRejectsBrokenMirrorBeforeCommit(t *testing.T) {
	s, dir, _ := newTestStore(t)
	index := filepath.Join(dir, mirrorIndexName)
	if err := os.Remove(index); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	batch := []MigrationAccount{{SourceID: "memory", Account: Account{Label: "模拟账号"}, Secret: sampleSecret(1)}}
	if _, err := s.MigrateAccounts(t.Context(), batch, "memory"); err == nil {
		t.Fatal("镜像索引不能写入时仍迁移成功")
	}
	if list, _, err := s.ListBasic(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("迁移报错后落盘 %d 个账号 %v", len(list), err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(t.Context(), batch, "memory"); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateAccountsRestoresMirrorsOnCommitFailure(t *testing.T) {
	s, dir, _ := newTestStore(t)
	ctx := t.Context()
	old := sampleSecret(1)
	saved, err := s.Save(Account{Label: "已有账号"}, old)
	if err != nil {
		t.Fatal(err)
	}
	// 外键延迟到提交时检查，确保故障发生在发布镜像后。
	for _, stmt := range []string{
		`CREATE TABLE reject_migration (account TEXT REFERENCES accounts(id) DEFERRABLE INITIALLY DEFERRED)`,
		`CREATE TRIGGER reject_after_mirror AFTER INSERT ON accounts BEGIN INSERT INTO reject_migration VALUES ('missing'); END`,
	} {
		if _, err := s.db.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	index := filepath.Join(dir, mirrorIndexName)
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	batch := []MigrationAccount{{SourceID: "new", Account: Account{Label: "新账号"}, Secret: sampleSecret(2)}}
	if _, err := s.MigrateAccounts(ctx, batch, "new"); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("未触发提交失败 %v", err)
	}
	files, err := s.mirrorSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	after, err := mirrorIndexBytes(files)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("账号镜像没有恢复 %v", err)
	}
	if raw, err := os.ReadFile(index); err != nil || !bytes.Equal(before, raw) {
		t.Fatalf("镜像索引没有恢复 %v", err)
	}
	if list, _, err := s.ListBasic(ctx); err != nil || len(list) != 1 || list[0].ID != saved.ID {
		t.Fatalf("迁移失败后原账号状态异常 %v", err)
	}
	if _, err := s.db.Exec(ctx, "DROP TRIGGER reject_after_mirror"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(ctx, batch, "new"); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateAccountsSuccessReplacesDuplicateAndRemovesObsoleteAttachment(t *testing.T) {
	s, dir, _ := newTestStore(t)
	oldSecret := sampleSecret(11)
	seeded := seedDuplicateAccounts(t, s, oldSecret)
	if err := s.SetLast(seeded.obsolete); err != nil {
		t.Fatal(err)
	}
	newSecret := sampleSecret(12)
	migratedSecret := oldSecret
	migratedSecret.ChannelToken = "token-migrated-shared"
	results, err := s.MigrateAccounts(t.Context(), []MigrationAccount{
		{SourceID: "mem-old", Account: Account{Label: "迁移标签"}, Secret: migratedSecret},
		{SourceID: "mem-new", Account: Account{Label: "新账号"}, Secret: newSecret},
	}, "mem-old")
	if err != nil {
		t.Fatalf("MigrateAccounts: %v", err)
	}
	if got := results["mem-old"]; got != seeded.oldID {
		t.Fatalf("mem-old mapped to %q, want existing %q", got, seeded.oldID)
	}
	newID := results["mem-new"]
	if !isLowerHex(newID, 32) || newID == seeded.oldID || newID == seeded.obsolete {
		t.Fatalf("mem-new mapped to invalid id %q", newID)
	}
	if n := countRows(t, s, `SELECT count(*) FROM accounts`); n != 2 {
		t.Fatalf("accounts rows = %d, want 2", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM accounts WHERE id = '`+seeded.obsolete+`'`); n != 0 {
		t.Fatal("obsolete duplicate row survived migration")
	}
	if n := countRows(t, s, `SELECT count(*) FROM account_tajiduo`); n != 1 {
		t.Fatalf("attachment rows = %d, want 1 (kept account only)", n)
	}
	if got := readAttachmentRaw(t, s, seeded.oldID); !bytes.Equal(got, seeded.oldTjd) {
		t.Fatal("kept account attachment changed")
	}
	list, _, err := s.ListBasic(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("ListBasic = %+v err=%v", list, err)
	}
	for _, a := range list {
		if a.ID == seeded.oldID && a.Label != "重复账号" {
			t.Fatalf("kept account label = %q, want existing label", a.Label)
		}
	}
	gotSecret, err := s.Unlock(seeded.oldID)
	if err != nil || gotSecret.ChannelToken != "token-migrated-shared" {
		t.Fatalf("Unlock(old) = %+v err=%v", gotSecret, err)
	}
	gotTjd, err := s.UnlockTajiduo(seeded.oldID)
	if err != nil || gotTjd != seeded.grant {
		t.Fatalf("UnlockTajiduo(old) = %+v err=%v", gotTjd, err)
	}
	if _, last, err := s.ListBasic(t.Context()); err != nil || last != seeded.oldID {
		t.Fatalf("last after migration = %q err=%v, want %q", last, err, seeded.oldID)
	}
	if n := countRows(t, s, `SELECT count(*) FROM account_state WHERE subject_key IS NOT NULL`); n != 1 {
		t.Fatal("migration did not persist the subject key")
	}
	if _, err := os.Stat(filepath.Join(dir, seeded.obsolete+tajiduoExt)); !os.IsNotExist(err) {
		t.Fatalf("obsolete attachment mirror still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, seeded.obsolete+recordExt)); !os.IsNotExist(err) {
		t.Fatalf("obsolete record mirror still exists: %v", err)
	}
}

func TestMigrateAccountsRollsBackOnSecondAccountFailure(t *testing.T) {
	s, _, _ := newTestStore(t)
	oldSecret := sampleSecret(21)
	seeded := seedDuplicateAccounts(t, s, oldSecret)
	if err := s.SetLast(seeded.obsolete); err != nil {
		t.Fatal(err)
	}
	migratedSecret := oldSecret
	migratedSecret.ChannelToken = "token-migrated-shared"
	entries := []MigrationAccount{
		{SourceID: "mem-old", Account: Account{Label: "迁移标签"}, Secret: migratedSecret},
		{SourceID: "mem-new", Account: Account{Label: "新账号"}, Secret: sampleSecret(22)},
	}
	if _, err := s.db.Exec(t.Context(), `CREATE TRIGGER inject_migrate_fail
		BEFORE INSERT ON accounts
		WHEN NEW.label = '新账号'
		BEGIN SELECT RAISE(ABORT, 'injected second account failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(t.Context(), entries, "mem-new"); err == nil {
		t.Fatal("MigrateAccounts succeeded despite injected second account failure")
	}
	assertDuplicatesIntact(t, s, seeded)
	if n := countRows(t, s, `SELECT count(*) FROM account_state WHERE subject_key IS NOT NULL`); n != 0 {
		t.Fatal("failed migration left a stored subject key")
	}
	if _, last, err := s.ListBasic(t.Context()); err != nil || last != seeded.obsolete {
		t.Fatalf("last after failed migration = %q err=%v, want %q", last, err, seeded.obsolete)
	}
	if _, err := s.db.Exec(t.Context(), `DROP TRIGGER inject_migrate_fail`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(t.Context(), entries, "mem-new"); err != nil {
		t.Fatalf("retry MigrateAccounts: %v", err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM accounts`); n != 2 {
		t.Fatalf("accounts rows after retry = %d, want 2", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM accounts WHERE id = '`+seeded.obsolete+`'`); n != 0 {
		t.Fatal("obsolete duplicate row survived retry")
	}
}

func TestMigrateAccountsRollsBackOnLastUpdateFailure(t *testing.T) {
	s, _, _ := newTestStore(t)
	oldSecret := sampleSecret(31)
	seeded := seedDuplicateAccounts(t, s, oldSecret)
	if err := s.SetLast(seeded.obsolete); err != nil {
		t.Fatal(err)
	}
	migratedSecret := oldSecret
	migratedSecret.ChannelToken = "token-migrated-shared"
	entries := []MigrationAccount{
		{SourceID: "mem-old", Account: Account{Label: "迁移标签"}, Secret: migratedSecret},
	}
	if _, err := s.db.Exec(t.Context(), `CREATE TRIGGER inject_migrate_fail
		BEFORE UPDATE OF last_account ON account_state
		BEGIN SELECT RAISE(ABORT, 'injected last failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(t.Context(), entries, "mem-old"); err == nil {
		t.Fatal("MigrateAccounts succeeded despite injected last update failure")
	}
	assertDuplicatesIntact(t, s, seeded)
	if n := countRows(t, s, `SELECT count(*) FROM account_state WHERE subject_key IS NOT NULL`); n != 0 {
		t.Fatal("failed migration left a stored subject key")
	}
	if _, last, err := s.ListBasic(t.Context()); err != nil || last != seeded.obsolete {
		t.Fatalf("last after failed migration = %q err=%v, want %q", last, err, seeded.obsolete)
	}
	if _, err := s.db.Exec(t.Context(), `DROP TRIGGER inject_migrate_fail`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateAccounts(t.Context(), entries, "mem-old"); err != nil {
		t.Fatalf("retry MigrateAccounts: %v", err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM accounts`); n != 1 {
		t.Fatalf("accounts rows after retry = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM account_tajiduo`); n != 1 {
		t.Fatalf("attachment rows after retry = %d, want 1", n)
	}
	if _, last, err := s.ListBasic(t.Context()); err != nil || last != seeded.oldID {
		t.Fatalf("last after retry = %q err=%v, want %q", last, err, seeded.oldID)
	}
	got, err := s.Unlock(seeded.oldID)
	if err != nil || got.ChannelToken != "token-migrated-shared" {
		t.Fatalf("Unlock(old) after retry = %+v err=%v", got, err)
	}
}

func TestMigrateAccountsEnforcesMaxAccountsAcrossBatch(t *testing.T) {
	s, _, _ := newTestStore(t)
	for i := 1; i < MaxAccounts; i++ {
		mustSave(t, s, fmt.Sprintf("已有账号%d", i), sampleSecret(100+i))
	}
	before := countRows(t, s, `SELECT count(*) FROM accounts`)
	if before != MaxAccounts-1 {
		t.Fatalf("seeded accounts = %d, want %d", before, MaxAccounts-1)
	}
	_, err := s.MigrateAccounts(t.Context(), []MigrationAccount{
		{SourceID: "mem-1", Account: Account{Label: "新账号一"}, Secret: sampleSecret(301)},
		{SourceID: "mem-2", Account: Account{Label: "新账号二"}, Secret: sampleSecret(302)},
	}, "mem-1")
	if !errors.Is(err, ErrTooManyAccounts) {
		t.Fatalf("MigrateAccounts over limit = %v, want ErrTooManyAccounts", err)
	}
	if got := countRows(t, s, `SELECT count(*) FROM accounts`); got != before {
		t.Fatalf("accounts after rejected migration = %d, want %d", got, before)
	}
}
