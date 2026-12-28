// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/playtime"
	"github.com/nerv-base/Oddward/internal/process"
)

const defaultPlayTimeHeartbeat = 60 * time.Second

// PlayTimeBackend adapts internal/playtime to the launcher UI boundary and
// tracks real game sessions launched through NativeManagedBackend.
type PlayTimeBackend struct {
	store     *playtime.Store
	now       func() time.Time
	loc       *time.Location
	heartbeat time.Duration
	newTicker func(time.Duration) (<-chan time.Time, func())
	changes   chan struct{}

	mu     sync.Mutex
	active map[*trackedNativeSession]struct{}
}

// NewPlayTimeBackend opens the playtime ledger and reconciles any session left
// open by an earlier launcher crash or forced exit.
func NewPlayTimeBackend(ctx context.Context, db *database.DB) (*PlayTimeBackend, error) {
	return newPlayTimeBackend(ctx, db, time.Now, time.Local, defaultPlayTimeHeartbeat)
}

func newPlayTimeBackend(ctx context.Context, db *database.DB, now func() time.Time, loc *time.Location, heartbeat time.Duration) (*PlayTimeBackend, error) {
	if db == nil {
		return nil, errors.New("playtime backend: database is required")
	}
	if now == nil {
		now = time.Now
	}
	if loc == nil {
		loc = time.Local
	}
	if heartbeat <= 0 {
		heartbeat = defaultPlayTimeHeartbeat
	}
	store := playtime.OpenWithClock(db, now)
	if _, err := store.ReconcileRunning(ctx); err != nil {
		return nil, err
	}
	return &PlayTimeBackend{
		store:     store,
		now:       now,
		loc:       loc,
		heartbeat: heartbeat,
		changes:   make(chan struct{}, 1),
		active:    make(map[*trackedNativeSession]struct{}),
	}, nil
}

// Close synchronously seals any still-running tracked session up to the current
// instant before the database closes on launcher shutdown.
func (b *PlayTimeBackend) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	list := make([]*trackedNativeSession, 0, len(b.active))
	for s := range b.active {
		list = append(list, s)
	}
	b.mu.Unlock()
	now := b.now()
	for _, s := range list {
		s.finalize(now, nil, playtime.StatusInterrupted)
	}
}

// Changes 返回合并后的变更信号，在会话开始、结束、软删除、撤销删除或物理删除后触发。
func (b *PlayTimeBackend) Changes() <-chan struct{} {
	if b == nil {
		return nil
	}
	return b.changes
}

func (b *PlayTimeBackend) notify() {
	if b == nil || b.changes == nil {
		return
	}
	select {
	case b.changes <- struct{}{}:
	default:
	}
}

// Load reads all local sessions and returns an aggregated UI snapshot for query.
func (b *PlayTimeBackend) Load(ctx context.Context, query launcher.PlayTimeQuery) (launcher.PlayTimeSnapshot, error) {
	sessions, err := b.store.ListSessions(ctx)
	if err != nil {
		return launcher.PlayTimeSnapshot{}, err
	}
	undoID, until, err := b.store.PendingUndo(ctx)
	if err != nil {
		return launcher.PlayTimeSnapshot{}, err
	}
	now := b.now()
	nowLocal := now.In(b.loc)
	year := query.Year
	if year < 2000 || year > 2100 {
		year = nowLocal.Year()
	}
	month := query.Month
	if month < 1 || month > 12 {
		month = int(nowLocal.Month())
	}

	snap := playtime.Aggregate(sessions, now, b.loc)
	out := launcher.PlayTimeSnapshot{UndoID: undoID, UndoUntil: until,
		FetchedAt: now,
		Summary: launcher.PlayTimeSummary{
			Hourly:         snap.Summary.Hourly,
			TotalDuration:  snap.Summary.TotalDuration,
			TodayDuration:  snap.Summary.TodayDuration,
			WeekDuration:   snap.Summary.WeekDuration,
			MonthDuration:  snap.Summary.MonthDuration,
			LaunchCount:    snap.Summary.LaunchCount,
			LongestSession: snap.Summary.LongestSession,
			AverageSession: snap.Summary.AverageSession,
			LastPlayedAt:   snap.Summary.LastPlayedAt,
		},
		Recent7:       projectPlayTimeDays(snap.RecentDays(7)),
		Recent30:      projectPlayTimeDays(snap.RecentDays(30)),
		HeatmapYear:   year,
		YearHeatmap:   projectPlayTimeDays(snap.YearHeatmap(year)),
		CalendarYear:  year,
		CalendarMonth: month,
		MonthDays:     projectPlayTimeDays(snap.MonthGrid(year, time.Month(month))),
		Years:         append([]int(nil), snap.Years...),
		Sessions:      make([]launcher.PlayTimeSession, 0, len(snap.Sessions)),
	}
	if snap.Summary.ActiveSession != nil {
		out.Summary.ActiveRunning = true
		out.Summary.ActiveStartedAt = snap.Summary.ActiveSession.StartedAt
	}
	for _, s := range snap.Sessions {
		var codeCopy *uint32
		if s.ExitCode != nil {
			v := *s.ExitCode
			codeCopy = &v
		}
		out.Sessions = append(out.Sessions, launcher.PlayTimeSession{
			ID:          s.ID,
			StartedAt:   s.StartedAt,
			EndedAt:     s.EndedAt,
			Duration:    s.EffectiveDuration(now),
			Status:      launcher.PlayTimeStatus(s.Status),
			ExitCode:    codeCopy,
			GameVersion: s.GameVersion,
		})
	}
	return out, nil
}

// Delete removes one finished session from SQLite.
func (b *PlayTimeBackend) Delete(ctx context.Context, id int64) error {
	if err := b.store.DeleteSession(ctx, id); err != nil {
		return playTimeDeleteError(err)
	}
	b.notify()
	return nil
}

// SoftDelete 软删除一条已结束记录，并在撤销窗口内保留恢复能力。
func (b *PlayTimeBackend) SoftDelete(ctx context.Context, id int64) error {
	if err := b.store.SoftDeleteSession(ctx, id); err != nil {
		return playTimeDeleteError(err)
	}
	b.notify()
	return nil
}

// UndoDelete 在撤销窗口内恢复一条软删除记录。
func (b *PlayTimeBackend) UndoDelete(ctx context.Context, id int64) error {
	if err := b.store.UndoDeleteSession(ctx, id); err != nil {
		if errors.Is(err, playtime.ErrUndoExpired) {
			return errors.New("撤销时间已过，该条游玩记录已删除")
		}
		if errors.Is(err, playtime.ErrNotFound) {
			return errors.New("该条游玩记录已不存在或无法撤销")
		}
		return err
	}
	b.notify()
	return nil
}

func playTimeDeleteError(err error) error {
	if errors.Is(err, playtime.ErrSessionRunning) {
		return errors.New("游戏正在运行，无法删除当前进行中的记录")
	}
	if errors.Is(err, playtime.ErrNotFound) {
		return errors.New("该条游玩记录已不存在")
	}
	return err
}

// Export writes all recorded sessions to path in the requested format.
func (b *PlayTimeBackend) Export(ctx context.Context, path string, format state.PlayTimeExportFormat) error {
	sessions, err := b.store.ListSessions(ctx)
	if err != nil {
		return err
	}
	f := playtime.ExportFormatJSON
	if format == state.PlayTimeExportCSV {
		f = playtime.ExportFormatCSV
	}
	return playtime.ExportToFile(path, f, sessions, b.now(), b.loc)
}

func projectPlayTimeDays(in []playtime.DayBucket) []launcher.PlayTimeDay {
	out := make([]launcher.PlayTimeDay, len(in))
	for i, d := range in {
		out[i] = launcher.PlayTimeDay{
			Date:     d.Date,
			Year:     d.Year,
			Month:    d.Month,
			Day:      d.Day,
			Weekday:  d.Weekday,
			Duration: d.Duration,
			Sessions: d.Sessions,
			Level:    d.Level,
		}
	}
	return out
}

type nativeSessionMetadata interface {
	Identity() process.Identity
	InstalledVersion() string
}

// PlayTimeTrackedSession is the tracked session surface returned to platform hosts.
type PlayTimeTrackedSession interface {
	Wait(context.Context) (uint32, error)
	Close() error
}

// PlayTimeSession is a started game session that exposes identity metadata.
type PlayTimeSession interface {
	PlayTimeTrackedSession
	Identity() process.Identity
	InstalledVersion() string
}

// TrackSession wraps a started platform session so launch time, heartbeats and
// confirmed exit state are persisted without elevated privileges.
func (b *PlayTimeBackend) TrackSession(ctx context.Context, inner PlayTimeSession) PlayTimeTrackedSession {
	return b.trackSession(ctx, inner)
}

// trackSession wraps a started native game session to persist start, periodic
// heartbeat and confirmed exit timestamps without touching elevated privileges.
func (b *PlayTimeBackend) trackSession(ctx context.Context, inner nativeSessionAPI) nativeSessionAPI {
	if b == nil || inner == nil {
		return inner
	}
	meta, ok := inner.(nativeSessionMetadata)
	if !ok {
		return inner
	}
	id := meta.Identity()
	if id.PID == 0 || id.CreationTime == 0 {
		return inner
	}
	writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	sessionID, err := b.store.BeginSession(writeCtx, id.PID, id.CreationTime, b.now(), meta.InstalledVersion())
	cancel()
	if err != nil {
		log.Printf("playtime begin session: %v", err)
		return inner
	}
	b.notify()
	hbCtx, hbCancel := context.WithCancel(context.Background())
	t := &trackedNativeSession{
		inner:     inner,
		backend:   b,
		sessionID: sessionID,
		hbCancel:  hbCancel,
		hbDone:    make(chan struct{}),
	}
	b.mu.Lock()
	b.active[t] = struct{}{}
	b.mu.Unlock()
	go t.heartbeatLoop(hbCtx)
	return t
}

type trackedNativeSession struct {
	inner      nativeSessionAPI
	backend    *PlayTimeBackend
	sessionID  int64
	hbCancel   context.CancelFunc
	hbDone     chan struct{}
	finishOnce sync.Once
}

func (t *trackedNativeSession) heartbeatLoop(ctx context.Context) {
	defer close(t.hbDone)
	var ticks <-chan time.Time
	var stop func()
	if t.backend.newTicker != nil {
		ticks, stop = t.backend.newTicker(t.backend.heartbeat)
	} else {
		ticker := time.NewTicker(t.backend.heartbeat)
		ticks, stop = ticker.C, ticker.Stop
	}
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = t.backend.store.TouchSession(writeCtx, t.sessionID, t.backend.now())
			cancel()
		}
	}
}

func (t *trackedNativeSession) finalize(endedAt time.Time, exitCode *uint32, status playtime.Status) {
	t.finishOnce.Do(func() {
		defer func() {
			t.backend.mu.Lock()
			delete(t.backend.active, t)
			t.backend.mu.Unlock()
		}()
		t.hbCancel()
		<-t.hbDone
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := t.backend.store.FinishSession(writeCtx, t.sessionID, endedAt, exitCode, status); err != nil {
			log.Printf("playtime finish session %d: %v", t.sessionID, err)
		}
		t.backend.notify()
	})
}

func (t *trackedNativeSession) Wait(ctx context.Context) (uint32, error) {
	code, err := t.inner.Wait(ctx)
	if err == nil {
		st := playtime.StatusCompleted
		if code != 0 {
			st = playtime.StatusCrashed
		}
		c := code
		t.finalize(t.backend.now(), &c, st)
		return code, nil
	}
	// Context cancellation means Oddward is shutting down while the game was still
	// observed alive up to this instant. Other errors mean observation was lost,
	// so commit only up to the last confirmed heartbeat (endedAt = zero).
	var endedAt time.Time
	if errors.Is(err, context.Canceled) || ctx.Err() != nil {
		endedAt = t.backend.now()
	}
	t.finalize(endedAt, nil, playtime.StatusInterrupted)
	return code, err
}

func (t *trackedNativeSession) Close() error {
	t.finalize(time.Time{}, nil, playtime.StatusInterrupted)
	return t.inner.Close()
}
