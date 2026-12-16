// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const exportSchemaV1 = "oddward.playtime.v1"

type exportJSONDoc struct {
	Schema     string              `json:"schema"`
	ExportedAt string              `json:"exported_at"`
	Summary    exportJSONSummary   `json:"summary"`
	Sessions   []exportJSONSession `json:"sessions"`
}

type exportJSONSummary struct {
	TotalSeconds   int64  `json:"total_seconds"`
	TodaySeconds   int64  `json:"today_seconds"`
	WeekSeconds    int64  `json:"week_seconds"`
	MonthSeconds   int64  `json:"month_seconds"`
	LaunchCount    int    `json:"launch_count"`
	LongestSeconds int64  `json:"longest_seconds"`
	AverageSeconds int64  `json:"average_seconds"`
	LastPlayedAt   string `json:"last_played_at,omitempty"`
}

type exportJSONSession struct {
	ID              int64   `json:"id"`
	StartedAt       string  `json:"started_at"`
	EndedAt         string  `json:"ended_at,omitempty"`
	DurationSeconds int64   `json:"duration_seconds"`
	Status          string  `json:"status"`
	ExitCode        *uint32 `json:"exit_code,omitempty"`
	GameVersion     string  `json:"game_version,omitempty"`
}

// ExportJSON writes a self-describing JSON snapshot of playtime summary and sessions.
func ExportJSON(w io.Writer, sessions []Session, now time.Time, loc *time.Location) error {
	if loc == nil {
		loc = time.Local
	}
	if now.IsZero() {
		now = time.Now()
	}
	snap := Aggregate(sessions, now, loc)
	doc := exportJSONDoc{
		Schema:     exportSchemaV1,
		ExportedAt: now.In(loc).Format(time.RFC3339),
		Summary: exportJSONSummary{
			TotalSeconds:   int64(snap.Summary.TotalDuration / time.Second),
			TodaySeconds:   int64(snap.Summary.TodayDuration / time.Second),
			WeekSeconds:    int64(snap.Summary.WeekDuration / time.Second),
			MonthSeconds:   int64(snap.Summary.MonthDuration / time.Second),
			LaunchCount:    snap.Summary.LaunchCount,
			LongestSeconds: int64(snap.Summary.LongestSession / time.Second),
			AverageSeconds: int64(snap.Summary.AverageSession / time.Second),
		},
		Sessions: make([]exportJSONSession, 0, len(snap.Sessions)),
	}
	if !snap.Summary.LastPlayedAt.IsZero() {
		doc.Summary.LastPlayedAt = snap.Summary.LastPlayedAt.In(loc).Format(time.RFC3339)
	}
	for _, s := range snap.Sessions {
		item := exportJSONSession{
			ID:              s.ID,
			StartedAt:       s.StartedAt.In(loc).Format(time.RFC3339),
			DurationSeconds: int64(s.EffectiveDuration(now) / time.Second),
			Status:          string(s.Status),
			ExitCode:        s.ExitCode,
			GameVersion:     s.GameVersion,
		}
		if !s.EndedAt.IsZero() {
			item.EndedAt = s.EndedAt.In(loc).Format(time.RFC3339)
		}
		doc.Sessions = append(doc.Sessions, item)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}

// ExportCSV writes sessions as UTF-8 CSV with BOM for clean Excel opening on Windows.
func ExportCSV(w io.Writer, sessions []Session, loc *time.Location) error {
	if loc == nil {
		loc = time.Local
	}
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	header := []string{"ID", "开始时间", "结束时间", "时长(秒)", "时长", "状态", "退出码", "游戏版本"}
	if err := cw.Write(header); err != nil {
		return err
	}
	now := time.Now()
	for _, s := range sessions {
		endStr := ""
		if !s.EndedAt.IsZero() {
			endStr = s.EndedAt.In(loc).Format("2006-01-02 15:04:05")
		}
		dur := s.EffectiveDuration(now)
		codeStr := ""
		if s.ExitCode != nil {
			codeStr = strconv.FormatUint(uint64(*s.ExitCode), 10)
		}
		row := []string{
			strconv.FormatInt(s.ID, 10),
			s.StartedAt.In(loc).Format("2006-01-02 15:04:05"),
			endStr,
			strconv.FormatInt(int64(dur/time.Second), 10),
			formatExportDuration(dur),
			statusLabelCN(s.Status),
			codeStr,
			safeCSVCell(s.GameVersion),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ExportToFile writes exported playtime data atomically via a same-directory temp file.
func ExportToFile(path string, format ExportFormat, sessions []Session, now time.Time, loc *time.Location) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("playtime: empty export path")
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".oddward-playtime-*.tmp")
	if err != nil {
		return fmt.Errorf("playtime: create export temp file: %w", err)
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	switch format {
	case ExportFormatCSV:
		err = ExportCSV(tmp, sessions, loc)
	default:
		err = ExportJSON(tmp, sessions, now, loc)
	}
	if err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("playtime: commit export file: %w", err)
	}
	success = true
	return nil
}

func safeCSVCell(s string) string {
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed == "" {
		return s
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + s
	}
	return s
}

func formatExportDuration(d time.Duration) string {
	if d <= 0 {
		return "0 分钟"
	}
	mins := int(d / time.Minute)
	if mins == 0 {
		return "< 1 分钟"
	}
	h, m := mins/60, mins%60
	if h == 0 {
		return fmt.Sprintf("%d 分钟", m)
	}
	if m == 0 {
		return fmt.Sprintf("%d 小时", h)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}

func statusLabelCN(st Status) string {
	switch st {
	case StatusRunning:
		return "游玩中"
	case StatusCompleted:
		return "正常结束"
	case StatusCrashed:
		return "异常退出"
	case StatusInterrupted:
		return "记录中断"
	default:
		return string(st)
	}
}
