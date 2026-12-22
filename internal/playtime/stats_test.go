// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"testing"
	"time"
)

func TestSplitByLocalDayCrossMidnightAndMultiDay(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)

	// Cross-midnight: Dec 15 23:15 -> Dec 16 01:45 (45m + 1h45m = 2h30m)
	start := time.Date(2026, 12, 15, 23, 15, 0, 0, loc)
	end := time.Date(2026, 12, 16, 1, 45, 0, 0, loc)
	slices := SplitByLocalDay(start, end, loc)
	if len(slices) != 2 {
		t.Fatalf("len(slices) = %d, want 2: %+v", len(slices), slices)
	}
	if slices[0].Date != "2026-12-15" || slices[0].Duration != 45*time.Minute {
		t.Fatalf("slice[0] = %+v, want 2026-12-15 / 45m", slices[0])
	}
	if slices[1].Date != "2026-12-16" || slices[1].Duration != 105*time.Minute {
		t.Fatalf("slice[1] = %+v, want 2026-12-16 / 1h45m", slices[1])
	}

	// Multi-day: Dec 14 23:00 -> Dec 16 02:00 (1h + 24h + 2h)
	start3 := time.Date(2026, 12, 14, 23, 0, 0, 0, loc)
	end3 := time.Date(2026, 12, 16, 2, 0, 0, 0, loc)
	slices3 := SplitByLocalDay(start3, end3, loc)
	if len(slices3) != 3 {
		t.Fatalf("len(slices3) = %d, want 3", len(slices3))
	}
	if slices3[0].Duration != time.Hour || slices3[1].Duration != 24*time.Hour || slices3[2].Duration != 2*time.Hour {
		t.Fatalf("unexpected 3-day split: %+v", slices3)
	}
}

func TestAggregateOverviewRecentMonthAndHeatmap(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	// Wednesday, Dec 16, 2026 at 18:00 CST.
	// Monday of this week is Dec 14, 2026.
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, loc)

	sessions := []Session{
		// Live session started 30m ago today.
		{
			ID: 4, PID: 400, CreationTime: 4,
			StartedAt: now.Add(-30 * time.Minute), LastSeenAt: now.Add(-1 * time.Minute),
			Status: StatusRunning, GameVersion: "0.4.1",
		},
		// Cross-midnight session: Tue Dec 15 23:00 -> Wed Dec 16 01:00 (1h Tue, 1h Wed)
		{
			ID: 3, PID: 300, CreationTime: 3,
			StartedAt: time.Date(2026, 12, 15, 23, 0, 0, 0, loc),
			EndedAt:   time.Date(2026, 12, 16, 1, 0, 0, 0, loc),
			Duration:  2 * time.Hour, Status: StatusCompleted,
		},
		// Earlier this month, previous week (Sun Dec 13, 3h)
		{
			ID: 2, PID: 200, CreationTime: 2,
			StartedAt: time.Date(2026, 12, 13, 14, 0, 0, 0, loc),
			EndedAt:   time.Date(2026, 12, 13, 17, 0, 0, 0, loc),
			Duration:  3 * time.Hour, Status: StatusCompleted,
		},
		// Previous month (Nov 20, 4h)
		{
			ID: 1, PID: 100, CreationTime: 1,
			StartedAt: time.Date(2026, 11, 20, 20, 0, 0, 0, loc),
			EndedAt:   time.Date(2026, 11, 21, 0, 0, 0, 0, loc),
			Duration:  4 * time.Hour, Status: StatusCompleted,
		},
	}

	snap := Aggregate(sessions, now, loc)
	wantTotal := 30*time.Minute + 2*time.Hour + 3*time.Hour + 4*time.Hour // 9h30m
	if snap.Summary.TotalDuration != wantTotal {
		t.Fatalf("TotalDuration = %v, want %v", snap.Summary.TotalDuration, wantTotal)
	}
	wantToday := 30*time.Minute + 1*time.Hour // 1h30m (running 30m + cross-midnight 1h)
	if snap.Summary.TodayDuration != wantToday {
		t.Fatalf("TodayDuration = %v, want %v", snap.Summary.TodayDuration, wantToday)
	}
	// Week starts Monday Dec 14: includes Dec 15 (1h) + Dec 16 (1h30m) = 2h30m; excludes Sun Dec 13!
	wantWeek := 2*time.Hour + 30*time.Minute
	if snap.Summary.WeekDuration != wantWeek {
		t.Fatalf("WeekDuration = %v, want %v", snap.Summary.WeekDuration, wantWeek)
	}
	// Month starts Dec 1: includes Dec 13 (3h) + Dec 15 (1h) + Dec 16 (1h30m) = 5h30m; excludes Nov 20!
	wantMonth := 5*time.Hour + 30*time.Minute
	if snap.Summary.MonthDuration != wantMonth {
		t.Fatalf("MonthDuration = %v, want %v", snap.Summary.MonthDuration, wantMonth)
	}
	if snap.Summary.LaunchCount != 4 {
		t.Fatalf("LaunchCount = %d, want 4", snap.Summary.LaunchCount)
	}
	if snap.Summary.LongestSession != 4*time.Hour {
		t.Fatalf("LongestSession = %v, want 4h", snap.Summary.LongestSession)
	}
	if snap.Summary.ActiveSession == nil || snap.Summary.ActiveSession.ID != 4 {
		t.Fatalf("ActiveSession = %+v, want ID 4", snap.Summary.ActiveSession)
	}

	// Recent 7 days: Dec 10 .. Dec 16.
	recent7 := snap.RecentDays(7)
	if len(recent7) != 7 {
		t.Fatalf("len(recent7) = %d, want 7", len(recent7))
	}
	if recent7[0].Date != "2026-12-10" || recent7[6].Date != "2026-12-16" {
		t.Fatalf("recent7 span = %s..%s, want 2026-12-10..2026-12-16", recent7[0].Date, recent7[6].Date)
	}
	if recent7[6].Duration != wantToday {
		t.Fatalf("recent7 today = %v, want %v", recent7[6].Duration, wantToday)
	}

	// MonthGrid for Dec 2026 has 31 days.
	dec := snap.MonthGrid(2026, time.December)
	if len(dec) != 31 {
		t.Fatalf("len(dec) = %d, want 31", len(dec))
	}
	if dec[12].Date != "2026-12-13" || dec[12].Duration != 3*time.Hour {
		t.Fatalf("dec 13 = %+v, want 3h", dec[12])
	}

	// YearHeatmap for 2026 has 365 days; played days get levels 1..4, unplayed days get 0.
	heatmap := snap.YearHeatmap(2026)
	if len(heatmap) != 365 {
		t.Fatalf("len(heatmap) = %d, want 365", len(heatmap))
	}
	if heatmap[0].Level != 0 {
		t.Fatalf("unplayed Jan 1 level = %d, want 0", heatmap[0].Level)
	}
	var foundMax bool
	for _, d := range heatmap {
		if d.Date == "2026-11-20" && d.Level == 4 {
			foundMax = true
		}
	}
	if !foundMax {
		t.Fatal("highest-duration day 2026-11-20 did not receive heatmap level 4")
	}
}

func TestHourlyAcrossMidnight(t *testing.T) {
	loc := time.FixedZone("Asia", 8*3600)
	start := time.Date(2026, 12, 15, 23, 45, 0, 0, loc)
	now := start.Add(95 * time.Minute)
	snap := Aggregate([]Session{
		{StartedAt: start.UTC(), Duration: 30 * time.Minute, EndedAt: start.Add(30 * time.Minute), Status: StatusInterrupted},
		{StartedAt: start.Add(30 * time.Minute), Status: StatusRunning},
	}, now, loc)
	h := snap.Summary.Hourly
	if h[23] != 15*time.Minute || h[0] != time.Hour || h[1] != 20*time.Minute {
		t.Fatal(h)
	}
}
