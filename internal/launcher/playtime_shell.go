// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"fmt"
	"time"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type playTimeResult struct {
	event    state.Event
	snapshot *PlayTimeSnapshot
}

type playtimeRuntime struct {
	snapshot     PlayTimeSnapshot
	out          chan playTimeResult
	started      bool
	watchStarted bool
	lastTickDate string
}

func (s *Shell) initPlayTime() {
	s.playtime = playtimeRuntime{
		out: make(chan playTimeResult, 8),
	}
}

// SetPlayTimeSnapshot injects a prebuilt playtime snapshot for UI tests and
// design preview frames without touching storage or goroutines.
func (s *Shell) SetPlayTimeSnapshot(snap PlayTimeSnapshot) {
	s.playtime.snapshot = snap
	s.Model.PlayTime.Loaded = true
	s.Model.PlayTime.Loading = false
	s.Model.PlayTime.Error = ""
	s.Model.PlayTime.ActiveRunning = snap.Summary.ActiveRunning
	s.Model.PlayTime.ActiveStartedAt = snap.Summary.ActiveStartedAt
	if s.Model.PlayTime.SelectedYear == 0 && snap.HeatmapYear > 0 {
		s.Model.PlayTime.SelectedYear = snap.HeatmapYear
	}
	if s.Model.PlayTime.SelectedMonth == 0 && snap.CalendarMonth > 0 {
		s.Model.PlayTime.SelectedMonth = snap.CalendarMonth
	}
	s.markDirty(dirtyHomeDock | dirtyOverlay)
	s.rescheduleTimers()
}

func (s *Shell) applyPlayTimeEffect(f state.Effect) bool {
	switch f.Kind {
	case state.EffectPlayTimeLoad:
		s.beginPlayTimeLoad(f.Token, PlayTimeQuery{Year: f.PlayTime.Year, Month: f.PlayTime.Month})
	case state.EffectPlayTimeDelete, state.EffectPlayTimeUndo:
		s.beginPlayTimeDelete(f.Token, f.PlayTime.SessionID, f.Kind == state.EffectPlayTimeUndo)
	case state.EffectPlayTimePickExport:
		s.beginPlayTimePickExport(f.Token, f.PlayTime.ExportFormat)
	case state.EffectPlayTimeExport:
		s.beginPlayTimeExport(f.Token, f.PlayTime.Path, f.PlayTime.ExportFormat)
	default:
		return false
	}
	return true
}

func (s *Shell) postPlayTime(ctx context.Context, res playTimeResult) {
	if ctx.Err() != nil {
		return
	}
	select {
	case s.playtime.out <- res:
		if ctx.Err() == nil {
			s.wake()
		}
	case <-ctx.Done():
	}
}

func (s *Shell) beginPlayTimeLoad(token uint64, query PlayTimeQuery) {
	backend := s.PlayTimeBackend
	if backend == nil {
		return
	}
	ctx := s.ctx
	go func() {
		loadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		snap, err := backend.Load(loadCtx, query)
		cancel()
		if err != nil {
			s.postPlayTime(ctx, playTimeResult{
				event: state.Event{Kind: state.PlayTimeLoadFailed, Token: token, Message: state.BriefError(err)},
			})
			return
		}
		s.postPlayTime(ctx, playTimeResult{
			event: state.Event{
				Kind: state.PlayTimeLoaded, Now: snap.FetchedAt,
				Token: token,
				PlayTime: state.PlayTimePayload{
					SessionID: snap.UndoID, UndoUntil: snap.UndoUntil, Year: snap.CalendarYear,
					Month:     snap.CalendarMonth,
					Running:   snap.Summary.ActiveRunning,
					StartedAt: snap.Summary.ActiveStartedAt,
				},
			},
			snapshot: &snap,
		})
	}()
}

func (s *Shell) beginPlayTimeDelete(token uint64, id int64, undo bool) {
	backend := s.PlayTimeBackend
	if backend == nil {
		s.postPlayTime(s.ctx, playTimeResult{
			event: state.Event{Kind: state.PlayTimeDeleteFailed, Token: token, Message: Localize("时长存储服务不可用。")},
		})
		return
	}
	ctx := s.ctx
	go func() {
		delCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		run, kind := backend.SoftDelete, state.PlayTimeDeleted
		if undo {
			run, kind = backend.UndoDelete, state.PlayTimeRestored
		}
		started := time.Now()
		err := run(delCtx, id)
		cancel()
		if err != nil {
			s.postPlayTime(ctx, playTimeResult{
				event: state.Event{Kind: state.PlayTimeDeleteFailed, Token: token, Message: state.BriefError(err)},
			})
			return
		}
		s.postPlayTime(ctx, playTimeResult{
			event: state.Event{Kind: kind, Token: token, Now: started, PlayTime: state.PlayTimePayload{SessionID: id}},
		})
	}()
}

func (s *Shell) beginPlayTimePickExport(token uint64, format state.PlayTimeExportFormat) {
	picker := s.PickPlayTimeExport
	if picker == nil {
		s.postPlayTime(s.ctx, playTimeResult{
			event: state.Event{Kind: state.PlayTimeExportFailed, Token: token, Message: Localize("系统文件保存对话框不可用。")},
		})
		return
	}
	ext := "json"
	if format == state.PlayTimeExportCSV {
		ext = "csv"
	}
	now := s.now
	if now.IsZero() {
		now = time.Now()
	}
	suggested := fmt.Sprintf("oddward-playtime-%s.%s", now.Local().Format("20060102"), ext)
	ctx := s.ctx
	go func() {
		path, err := picker(ctx, suggested, format)
		if err != nil {
			s.postPlayTime(ctx, playTimeResult{
				event: state.Event{Kind: state.PlayTimeExportFailed, Token: token, Message: state.BriefError(err)},
			})
			return
		}
		s.postPlayTime(ctx, playTimeResult{
			event: state.Event{Kind: state.PlayTimeExportPicked, Token: token, Path: path},
		})
	}()
}

func (s *Shell) beginPlayTimeExport(token uint64, path string, format state.PlayTimeExportFormat) {
	backend := s.PlayTimeBackend
	if backend == nil {
		s.postPlayTime(s.ctx, playTimeResult{
			event: state.Event{Kind: state.PlayTimeExportFailed, Token: token, Message: Localize("时长存储服务不可用。")},
		})
		return
	}
	ctx := s.ctx
	go func() {
		expCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := backend.Export(expCtx, path, format)
		cancel()
		if err != nil {
			s.postPlayTime(ctx, playTimeResult{
				event: state.Event{Kind: state.PlayTimeExportFailed, Token: token, Message: state.BriefError(err)},
			})
			return
		}
		s.postPlayTime(ctx, playTimeResult{
			event: state.Event{Kind: state.PlayTimeExported, Token: token},
		})
	}()
}

func (s *Shell) syncPlayTime() {
	if s.PlayTimeBackend != nil && !s.playtime.watchStarted {
		s.playtime.watchStarted = true
		if ch := s.PlayTimeBackend.Changes(); ch != nil {
			ctx := s.ctx
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case _, ok := <-ch:
						if !ok {
							return
						}
						s.postPlayTime(ctx, playTimeResult{
							event: state.Event{Kind: state.PlayTimeLoad},
						})
					}
				}
			}()
		}
	}
	for {
		select {
		case res := <-s.playtime.out:
			if res.event.Kind == state.PlayTimeLoad {
				res.event.Now = s.now
			}
			if res.snapshot != nil && res.event.Token == s.Model.PlayTime.LoadRequest {
				s.playtime.snapshot = *res.snapshot
			}
			s.Dispatch(res.event)
		default:
			if !s.playtime.started && s.PlayTimeBackend != nil && !s.Model.PlayTime.Loaded && !s.Model.PlayTime.Loading {
				s.playtime.started = true
				s.Dispatch(state.Event{Kind: state.PlayTimeLoad, Now: s.now})
			}
			return
		}
	}
}

// playTimeRefNow returns the current UI clock, never earlier than the snapshot's
// recorded FetchedAt timestamp so backwards clock skew cannot zero live counters.
func (s *Shell) playTimeRefNow() time.Time {
	now := s.now
	if now.IsZero() {
		now = time.Now()
	}
	if !s.playtime.snapshot.FetchedAt.IsZero() && now.Before(s.playtime.snapshot.FetchedAt) {
		return s.playtime.snapshot.FetchedAt
	}
	return now
}

// playTimeLiveDelta reports real elapsed wall time since FetchedAt while a
// game session is actively running, or 0 otherwise.
func (s *Shell) playTimeLiveDelta() time.Duration {
	sum := s.playtime.snapshot.Summary
	if !sum.ActiveRunning || sum.ActiveStartedAt.IsZero() || s.playtime.snapshot.FetchedAt.IsZero() {
		return 0
	}
	now := s.playTimeRefNow()
	if !now.After(s.playtime.snapshot.FetchedAt) {
		return 0
	}
	return now.Sub(s.playtime.snapshot.FetchedAt)
}

// playTimeLiveSummary returns the snapshot summary adjusted only by real elapsed
// wall time since FetchedAt when an observed game session is currently running.
func (s *Shell) playTimeLiveSummary() (PlayTimeSummary, time.Duration) {
	sum := s.playtime.snapshot.Summary
	if !sum.ActiveRunning || sum.ActiveStartedAt.IsZero() {
		return sum, 0
	}
	now := s.playTimeRefNow()
	activeElapsed := max(now.Sub(sum.ActiveStartedAt), 0)
	if delta := s.playTimeLiveDelta(); delta > 0 {
		sum.TotalDuration += delta
		sum.TodayDuration += delta
		sum.WeekDuration += delta
		sum.MonthDuration += delta
		if activeElapsed > sum.LongestSession {
			sum.LongestSession = activeElapsed
		}
	}
	return sum, activeElapsed
}

// playTimeLiveDays projects a day series (7d/30d bars, yearly heatmap, or
// monthly calendar) with live elapsed time added to today's bucket while a game
// session is actively running, recomputing intensity tiers consistently.
func (s *Shell) playTimeLiveDays(days []PlayTimeDay) []PlayTimeDay {
	delta := s.playTimeLiveDelta()
	if delta <= 0 || len(days) == 0 {
		return days
	}
	todayKey := s.playTimeRefNow().Local().Format("2006-01-02")
	todayIdx := -1
	for i := range days {
		if days[i].Date == todayKey {
			todayIdx = i
			break
		}
	}
	if todayIdx < 0 {
		return days
	}
	out := make([]PlayTimeDay, len(days))
	copy(out, days)
	out[todayIdx].Duration += delta
	var maxDur time.Duration
	for _, d := range out {
		if d.Duration > maxDur {
			maxDur = d.Duration
		}
	}
	if maxDur > 0 {
		for i := range out {
			out[i].Level = playTimeDayLevel(out[i].Duration, maxDur)
		}
	}
	return out
}

func playTimeDayLevel(d, maxDur time.Duration) uint8 {
	if d <= 0 || maxDur <= 0 {
		return 0
	}
	ratio := float64(d) / float64(maxDur)
	switch {
	case ratio > 0.75:
		return 4
	case ratio > 0.50:
		return 3
	case ratio > 0.25:
		return 2
	default:
		return 1
	}
}
