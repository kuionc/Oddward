// SPDX-License-Identifier: GPL-3.0-or-later

package launchlog

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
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

	input := "open https://example.invalid/event?token=supersecret&uid=42 failed; Authorization: Bearer eyJsecret123 {\"access_token\": \"jsonsecret\", \"phone\": \"13800138000\"}\n"
	if _, err := w.Write([]byte(input)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v err=%v", entries, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{"supersecret", "eyJsecret123", "jsonsecret", "13800138000"} {
		if strings.Contains(text, secret) {
			t.Fatalf("log file leaked sensitive value %q: %q", secret, text)
		}
	}
	if !strings.Contains(text, "https://example.invalid/event?<redacted>") {
		t.Fatalf("expected URL query redaction, got %q", text)
	}
}

func TestOpenRejectsRelativeDir(t *testing.T) {
	if _, err := Open(Options{Dir: "relative-logs"}); err == nil {
		t.Fatal("Open accepted relative directory")
	}
}
