// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

// PlayTimeStatus mirrors the recorded lifecycle status of one game session.
type PlayTimeStatus string

const (
	PlayTimeRunning     PlayTimeStatus = "running"
	PlayTimeCompleted   PlayTimeStatus = "completed"
	PlayTimeCrashed     PlayTimeStatus = "crashed"
	PlayTimeInterrupted PlayTimeStatus = "interrupted"
)

// PlayTimeSession is the UI projection of one recorded game launch session.
type PlayTimeSession struct {
	ID          int64
	StartedAt   time.Time
	EndedAt     time.Time
	Duration    time.Duration
	Status      PlayTimeStatus
	ExitCode    *uint32
	GameVersion string
}

// PlayTimeDay is the UI projection of one local calendar day's play activity.
type PlayTimeDay struct {
	Date     string
	Year     int
	Month    time.Month
	Day      int
	Weekday  time.Weekday
	Duration time.Duration
	Sessions int
	Level    uint8 // 0..4 intensity tier
}

// PlayTimeSummary holds overview metrics projected from real observed sessions.
type PlayTimeSummary struct {
	Hourly          [24]time.Duration
	TotalDuration   time.Duration
	TodayDuration   time.Duration
	WeekDuration    time.Duration
	MonthDuration   time.Duration
	LaunchCount     int
	LongestSession  time.Duration
	AverageSession  time.Duration
	LastPlayedAt    time.Time
	ActiveRunning   bool
	ActiveStartedAt time.Time
}

// PlayTimeQuery selects which calendar year and month the backend projects.
type PlayTimeQuery struct {
	Year  int
	Month int // 1..12
}

// PlayTimeSnapshot is one consistent, immutable projection of local playtime.
type PlayTimeSnapshot struct {
	UndoID        int64
	UndoUntil     time.Time
	FetchedAt     time.Time
	Summary       PlayTimeSummary
	Recent7       []PlayTimeDay
	Recent30      []PlayTimeDay
	HeatmapYear   int
	YearHeatmap   []PlayTimeDay
	CalendarYear  int
	CalendarMonth int
	MonthDays     []PlayTimeDay
	Years         []int
	Sessions      []PlayTimeSession
}

// PlayTimeBackend provides local-only playtime reads, deletion and export off the UI thread.
type PlayTimeBackend interface {
	Load(ctx context.Context, query PlayTimeQuery) (PlayTimeSnapshot, error)
	SoftDelete(ctx context.Context, id int64) error
	UndoDelete(ctx context.Context, id int64) error
	Export(ctx context.Context, path string, format state.PlayTimeExportFormat) error
	Changes() <-chan struct{}
}
