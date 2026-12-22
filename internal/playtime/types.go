// SPDX-License-Identifier: GPL-3.0-or-later

// Package playtime persists and aggregates local, game-wide play sessions
// observed from Oddward's verified game launch lifecycle.
package playtime

import (
	"errors"
	"time"
)

// Status describes the observed lifecycle state of one recorded session.
type Status string

const (
	StatusRunning     Status = "running"
	StatusCompleted   Status = "completed"
	StatusCrashed     Status = "crashed"
	StatusInterrupted Status = "interrupted"
)

// ExportFormat selects the serialization format for exported playtime data.
type ExportFormat uint8

const (
	ExportFormatJSON ExportFormat = iota
	ExportFormatCSV
)

var (
	// ErrInvalidIdentity reports a missing PID or process creation FILETIME.
	ErrInvalidIdentity = errors.New("playtime: invalid process identity")
	// ErrNotFound reports a session ID that does not exist in storage.
	ErrNotFound = errors.New("playtime: session not found")
	// ErrSessionRunning refuses deleting a session that is still live.
	ErrSessionRunning = errors.New("playtime: cannot delete a running session")
	// ErrUndoExpired 表示十秒撤销期已经结束。
	ErrUndoExpired = errors.New("playtime: undo window has expired")
)

// UndoWindow 是一次游玩记录软删除后可撤销的固定时长。
const UndoWindow = 10 * time.Second

// Session is one observed game launch and its confirmed runtime.
type Session struct {
	ID           int64
	PID          uint32
	CreationTime uint64
	StartedAt    time.Time
	EndedAt      time.Time
	LastSeenAt   time.Time
	Duration     time.Duration
	Status       Status
	ExitCode     *uint32
	GameVersion  string
}

// EffectiveEnd returns the honest end timestamp for aggregation.
// Finished sessions use EndedAt (falling back to LastSeenAt if zero);
// running sessions use now clamped to at least StartedAt/LastSeenAt.
func (s Session) EffectiveEnd(now time.Time) time.Time {
	if s.Status == StatusRunning {
		end := now
		if end.Before(s.LastSeenAt) {
			end = s.LastSeenAt
		}
		if end.Before(s.StartedAt) {
			end = s.StartedAt
		}
		return end
	}
	if !s.EndedAt.IsZero() {
		if s.EndedAt.Before(s.StartedAt) {
			return s.StartedAt
		}
		return s.EndedAt
	}
	if s.LastSeenAt.After(s.StartedAt) {
		return s.LastSeenAt
	}
	return s.StartedAt
}

// EffectiveDuration returns the non-negative observed duration of the session.
func (s Session) EffectiveDuration(now time.Time) time.Duration {
	if s.Status == StatusRunning {
		if now.After(s.StartedAt) {
			return now.Sub(s.StartedAt)
		}
		if s.LastSeenAt.After(s.StartedAt) {
			return s.LastSeenAt.Sub(s.StartedAt)
		}
		return max(s.Duration, 0)
	}
	if s.Duration > 0 {
		return s.Duration
	}
	end := s.EffectiveEnd(now)
	if end.After(s.StartedAt) {
		return end.Sub(s.StartedAt)
	}
	return 0
}

// DayBucket summarizes all play time attributed to one local calendar date.
type DayBucket struct {
	Date     string // YYYY-MM-DD in local time
	Year     int
	Month    time.Month
	Day      int
	Weekday  time.Weekday
	Duration time.Duration
	Sessions int   // sessions started on this local date
	Level    uint8 // 0 (none) .. 4 (highest activity tier)
}

// Summary holds overview metrics across all recorded sessions.
type Summary struct {
	Hourly         [24]time.Duration
	TotalDuration  time.Duration
	TodayDuration  time.Duration
	WeekDuration   time.Duration
	MonthDuration  time.Duration
	LaunchCount    int
	LongestSession time.Duration
	AverageSession time.Duration
	LastPlayedAt   time.Time
	ActiveSession  *Session
}

// Snapshot is an immutable, pre-aggregated view over a list of sessions at a
// specific reference instant and timezone.
type Snapshot struct {
	Now      time.Time
	Location *time.Location
	Summary  Summary
	Sessions []Session
	Daily    map[string]DayBucket
	Years    []int // sorted ascending years that have data (plus current year)
}
