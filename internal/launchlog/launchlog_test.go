// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWriterCreatesRotatesPrunesAndClearsLogs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)
	var mirror bytes.Buffer
	w, err := Open(Options{
		Dir:           dir,
		MaxFileBytes:  128,
		MaxTotalBytes: 400,
		MaxFiles:      3,
		Mirror:        &mirror,
		Now:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// Write enough lines to trigger size rotation and retention pruning.
	for i := 0; i < 8; i++ {
		line := strings.Repeat("x", 60) + "\n"
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if mirror.Len() == 0 {
		t.Fatal("mirror sink did not receive log output")
	}

	// Day rollover creates a new dated log file while pruning to MaxFiles.
	now = now.Add(24 * time.Hour)
	if _, err := w.Write([]byte("next day event\n")); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var logNames []string
	var total int64
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			logNames = append(logNames, e.Name())
			if info, err := e.Info(); err == nil {
				total += info.Size()
			}
		}
	}
	if len(logNames) == 0 || len(logNames) > 3 {
		t.Fatalf("retained log files = %v, want 1..3", logNames)
	}
	if total > 400 {
		t.Fatalf("retained total bytes = %d, want <= 400", total)
	}

	// Non-log files must not be removed by Clear; all .log files (including the
	// currently open file) must be removed cleanly on Windows.
	keep := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.Clear(context.Background()); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			t.Fatalf("Clear left log file behind: %s", e.Name())
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("Clear removed non-log file: %v", err)
	}

	// Subsequent writes lazily reopen a new log file.
	if _, err := w.Write([]byte("after clear\n")); err != nil {
		t.Fatalf("write after clear: %v", err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundNew := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatal("write after clear did not recreate a log file")
	}
}

func TestWriterSanitizesQueriesAndSecrets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	w, err := Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	lines := []string{
		"open https://example.invalid/event?token=supersecret&uid=42 failed; Authorization: Bearer eyJsecret123 {\"access_token\": \"jsonsecret\", \"phone\": \"13800138000\"}\n",
		"Cookie: a=1; ltuid=99; cookie_token=COOKIE_SECRET\n",
		"Set-Cookie: stoken=SET_COOKIE_STOKEN; Path=/; HttpOnly\n",
		"login failed password: \"my secret pass\" stoken=STOKEN_VAL ltoken=LTOKEN_VAL\n",
	}
	for _, line := range lines {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var logEntries []os.DirEntry
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			logEntries = append(logEntries, e)
		}
	}
	if len(logEntries) != 1 {
		t.Fatalf("log entries = %v", logEntries)
	}
	raw, err := os.ReadFile(filepath.Join(dir, logEntries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{
		"supersecret", "eyJsecret123", "jsonsecret", "13800138000",
		"COOKIE_SECRET", "ltuid=99", "SET_COOKIE_STOKEN",
		"my secret pass", "STOKEN_VAL", "LTOKEN_VAL",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("log file leaked sensitive value %q: %q", secret, text)
		}
	}
	if !strings.Contains(text, "https://example.invalid/event?<redacted>") {
		t.Fatalf("expected URL query redaction, got %q", text)
	}
	if !strings.Contains(text, "Cookie: <redacted>") {
		t.Fatalf("expected full Cookie header redaction, got %q", text)
	}
	if !strings.Contains(text, `password: "<redacted>"`) {
		t.Fatalf("expected quoted password redaction, got %q", text)
	}
}

func TestWriterRotationRenameFailureSwitchesToNewFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)
	w, err := Open(Options{
		Dir:           dir,
		MaxFileBytes:  100,
		MaxTotalBytes: 600,
		MaxFiles:      5,
		Now:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// Write one line to create the base log file, then hold an exclusive
	// non-share-delete lock via rename failure simulation or real file lock:
	// open a handle without FILE_SHARE_DELETE on Windows so rename fails!
	first := strings.Repeat("a", 80) + "\n"
	if _, err := w.Write([]byte(first)); err != nil {
		t.Fatal(err)
	}
	basePath := filepath.Join(dir, "oddward-2026-12-16.log")
	blocker, err := os.Open(basePath)
	if err != nil {
		t.Fatalf("open base log to block rename: %v", err)
	}
	defer blocker.Close()

	// Next write exceeds MaxFileBytes (81 + 81 > 100). Rename of basePath will
	// fail on Windows because blocker holds an open handle without SHARE_DELETE;
	// Writer must NOT keep appending past MaxFileBytes to basePath — it must
	// switch to a fresh rotated filename.
	second := strings.Repeat("b", 80) + "\n"
	if _, err := w.Write([]byte(second)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	baseInfo, err := os.Stat(basePath)
	if err != nil {
		t.Fatal(err)
	}
	if baseInfo.Size() > 100 {
		t.Fatalf("base log grew past MaxFileBytes after failed rename: size=%d", baseInfo.Size())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	logCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			logCount++
		}
	}
	if logCount < 2 {
		t.Fatalf("expected fallback indexed log file after failed rename, got %d log files", logCount)
	}
}

func TestTwoWritersConcurrentRotationRespectsBounds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)
	opts := Options{
		Dir:           dir,
		MaxFileBytes:  160,
		MaxTotalBytes: 800,
		MaxFiles:      4,
		Now:           func() time.Time { return now },
	}
	w1, err := Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer w1.Close()
	w2, err := Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for id, w := range []*Writer{w1, w2} {
		wg.Add(1)
		go func(id int, w *Writer) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				line := fmt.Sprintf("proc=%d seq=%02d %s\n", id, i, strings.Repeat("z", 40))
				if _, werr := w.Write([]byte(line)); werr != nil {
					errs <- werr
					return
				}
			}
		}(id, w)
	}
	wg.Wait()
	close(errs)
	for werr := range errs {
		t.Fatalf("concurrent write failed: %v", werr)
	}
	if err := w1.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w2.Close(); err != nil {
		t.Fatal(err)
	}
	// Verify every retained log file is non-empty and within retention count.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			count++
		}
	}
	if count == 0 || count > opts.MaxFiles {
		t.Fatalf("concurrent writers left %d log files, want 1..%d", count, opts.MaxFiles)
	}

	// Second pass with generous retention verifies concurrent rotation never
	// overwrites another writer's rotated file or drops lines.
	noPruneDir := filepath.Join(t.TempDir(), "noprune")
	noPruneOpts := Options{
		Dir:           noPruneDir,
		MaxFileBytes:  180,
		MaxTotalBytes: 64 << 10,
		MaxFiles:      64,
		Now:           func() time.Time { return now },
	}
	a, err := Open(noPruneOpts)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(noPruneOpts)
	if err != nil {
		t.Fatal(err)
	}
	var wg2 sync.WaitGroup
	errs2 := make(chan error, 2)
	for id, w := range []*Writer{a, b} {
		wg2.Add(1)
		go func(id int, w *Writer) {
			defer wg2.Done()
			for i := 0; i < 20; i++ {
				line := fmt.Sprintf("marker=%d-%02d %s\n", id, i, strings.Repeat("q", 50))
				if _, werr := w.Write([]byte(line)); werr != nil {
					errs2 <- werr
					return
				}
			}
		}(id, w)
	}
	wg2.Wait()
	close(errs2)
	for werr := range errs2 {
		t.Fatalf("no-prune concurrent write failed: %v", werr)
	}
	_ = a.Close()
	_ = b.Close()

	var combined strings.Builder
	entries, err = os.ReadDir(noPruneDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			raw, rerr := os.ReadFile(filepath.Join(noPruneDir, e.Name()))
			if rerr != nil {
				t.Fatal(rerr)
			}
			combined.Write(raw)
		}
	}
	allText := combined.String()
	for id := 0; id < 2; id++ {
		for i := 0; i < 20; i++ {
			want := fmt.Sprintf("marker=%d-%02d", id, i)
			if !strings.Contains(allText, want) {
				t.Fatalf("concurrent rotation lost line %q", want)
			}
		}
	}
}

func TestOpenRejectsRelativeDir(t *testing.T) {
	if _, err := Open(Options{Dir: "relative-logs"}); err == nil {
		t.Fatal("Open accepted relative directory")
	}
}
