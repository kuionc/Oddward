// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExportJSONAndCSV(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, loc)
	code0 := uint32(0)
	sessions := []Session{
		{
			ID: 1, PID: 1001, CreationTime: 999001,
			StartedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, loc),
			EndedAt:   time.Date(2026, 12, 16, 11, 30, 0, 0, loc),
			Duration:  90 * time.Minute, Status: StatusCompleted,
			ExitCode: &code0, GameVersion: "=0.4.1",
		},
	}

	var jsonBuf bytes.Buffer
	if err := ExportJSON(&jsonBuf, sessions, now, loc); err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	var payload struct {
		Schema  string `json:"schema"`
		Summary struct {
			LaunchCount  int   `json:"launch_count"`
			TotalSeconds int64 `json:"total_seconds"`
		} `json:"summary"`
		Sessions []struct {
			ID              int64  `json:"id"`
			DurationSeconds int64  `json:"duration_seconds"`
			Status          string `json:"status"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &payload); err != nil {
		t.Fatalf("invalid exported JSON: %v\n%s", err, jsonBuf.String())
	}
	if payload.Schema != "oddward.playtime.v1" || payload.Summary.LaunchCount != 1 || payload.Summary.TotalSeconds != 5400 {
		t.Fatalf("unexpected JSON summary: %+v", payload)
	}
	if len(payload.Sessions) != 1 || payload.Sessions[0].DurationSeconds != 5400 || payload.Sessions[0].Status != "completed" {
		t.Fatalf("unexpected JSON sessions: %+v", payload.Sessions)
	}

	var csvBuf bytes.Buffer
	if err := ExportCSV(&csvBuf, sessions, loc); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	raw := csvBuf.Bytes()
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("ExportCSV must include UTF-8 BOM for Windows Excel compatibility")
	}
	rows, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("CSV rows = %d, want 2", len(rows))
	}
	if rows[1][3] != "5400" {
		t.Fatalf("duration seconds column = %q, want 5400", rows[1][3])
	}
	// Formula injection prefix '=' in game_version must be neutralized.
	if strings.HasPrefix(rows[1][7], "=") {
		t.Fatalf("CSV formula cell was not neutralized: %q", rows[1][7])
	}

	// Atomic ExportToFile creates the file without leaving temporary files.
	dir := t.TempDir()
	outPath := filepath.Join(dir, "playtime.json")
	if err := ExportToFile(outPath, ExportFormatJSON, sessions, now, loc); err != nil {
		t.Fatalf("ExportToFile: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "playtime.json" {
		t.Fatalf("ExportToFile left unexpected files: %v (err=%v)", entries, err)
	}
}
