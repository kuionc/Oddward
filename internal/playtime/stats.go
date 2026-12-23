// SPDX-License-Identifier: GPL-3.0-or-later

package playtime

import (
	"sort"
	"time"
)

const dateLayout = "2006-01-02"

// DaySlice is the portion of a session falling inside one local calendar day.
type DaySlice struct {
	Date     string
	Year     int
	Month    time.Month
	Day      int
	Weekday  time.Weekday
	Duration time.Duration
}

// SplitByLocalDay partitions [start, end) across local midnight boundaries.
// It uses time.Time.Sub across local day starts so DST transitions remain exact.
func SplitByLocalDay(start, end time.Time, loc *time.Location) []DaySlice {
	if loc == nil {
		loc = time.Local
	}
	if !end.After(start) {
		return nil
	}
	cur := start.In(loc)
	limit := end.In(loc)
	var out []DaySlice
	for cur.Before(limit) {
		y, m, d := cur.Date()
		nextMidnight := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
		segEnd := nextMidnight
		if segEnd.After(limit) {
			segEnd = limit
		}
		dur := segEnd.Sub(cur)
		if dur > 0 {
			out = append(out, DaySlice{
				Date:     cur.Format(dateLayout),
				Year:     y,
				Month:    m,
				Day:      d,
				Weekday:  cur.Weekday(),
				Duration: dur,
			})
		}
		if !segEnd.After(cur) {
			break
		}
		cur = segEnd
	}
	return out
}

// Aggregate computes overview metrics and per-local-day totals from sessions
// relative to now and loc. It performs no I/O and never mutates the caller's slice.
func Aggregate(sessions []Session, now time.Time, loc *time.Location) Snapshot {
	if loc == nil {
		loc = time.Local
	}
	if now.IsZero() {
		now = time.Now()
	}
	nowLocal := now.In(loc)
	todayKey := nowLocal.Format(dateLayout)
	daysSinceMonday := (int(nowLocal.Weekday()) + 6) % 7
	weekStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day()-daysSinceMonday, 0, 0, 0, 0, loc)
	weekStartKey := weekStart.Format(dateLayout)
	curYear, curMonth, _ := nowLocal.Date()

	copied := make([]Session, len(sessions))
	copy(copied, sessions)
	sort.SliceStable(copied, func(i, j int) bool {
		if !copied[i].StartedAt.Equal(copied[j].StartedAt) {
			return copied[i].StartedAt.After(copied[j].StartedAt)
		}
		return copied[i].ID > copied[j].ID
	})

	daily := make(map[string]DayBucket, len(copied))
	yearSet := map[int]struct{}{curYear: {}}
	var summary Summary

	ensureBucket := func(t time.Time) DayBucket {
		key := t.Format(dateLayout)
		if b, ok := daily[key]; ok {
			return b
		}
		y, m, d := t.Date()
		return DayBucket{
			Date:    key,
			Year:    y,
			Month:   m,
			Day:     d,
			Weekday: t.Weekday(),
		}
	}

	for i := range copied {
		sess := copied[i]
		dur := sess.EffectiveDuration(now)
		end := sess.EffectiveEnd(now)

		summary.LaunchCount++
		summary.TotalDuration += dur
		// 按实际经过的时间推进，夏令时回拨时同一小时的两段会合并。
		if !sess.StartedAt.IsZero() {
			for cur, left := sess.StartedAt.In(loc), dur; left > 0; {
				span := time.Hour - time.Duration(cur.Minute())*time.Minute - time.Duration(cur.Second())*time.Second - time.Duration(cur.Nanosecond())
				if _, until := cur.ZoneBounds(); until.After(cur) {
					span = min(span, until.Sub(cur))
				}
				span = min(span, left)
				summary.Hourly[cur.Hour()] += span
				cur = cur.Add(span)
				left -= span
			}
		}
		if dur > summary.LongestSession {
			summary.LongestSession = dur
		}
		activityAt := end
		if sess.Status == StatusRunning {
			if summary.ActiveSession == nil {
				active := sess
				summary.ActiveSession = &active
			}
			if now.After(activityAt) {
				activityAt = now
			}
		}
		if activityAt.After(summary.LastPlayedAt) {
			summary.LastPlayedAt = activityAt
		}

		startLocal := sess.StartedAt.In(loc)
		sb := ensureBucket(startLocal)
		sb.Sessions++
		daily[sb.Date] = sb
		yearSet[sb.Year] = struct{}{}

		slices := SplitByLocalDay(sess.StartedAt, end, loc)
		wallSpan := end.Sub(sess.StartedAt)
		var assigned time.Duration
		for idx, sl := range slices {
			sliceDur := sl.Duration
			// Preserve exact stored duration if it differs from wall span.
			if wallSpan > 0 && dur != wallSpan {
				if idx == len(slices)-1 {
					sliceDur = max(dur-assigned, 0)
				} else {
					sliceDur = time.Duration(float64(dur) * (float64(sl.Duration) / float64(wallSpan)))
					assigned += sliceDur
				}
			}
			b, ok := daily[sl.Date]
			if !ok {
				b = DayBucket{
					Date:    sl.Date,
					Year:    sl.Year,
					Month:   sl.Month,
					Day:     sl.Day,
					Weekday: sl.Weekday,
				}
			}
			b.Duration += sliceDur
			daily[sl.Date] = b
			yearSet[sl.Year] = struct{}{}

			if sl.Date == todayKey {
				summary.TodayDuration += sliceDur
			}
			if sl.Date >= weekStartKey && sl.Date <= todayKey {
				summary.WeekDuration += sliceDur
			}
			if sl.Year == curYear && sl.Month == curMonth {
				summary.MonthDuration += sliceDur
			}
		}
	}

	if summary.LaunchCount > 0 {
		summary.AverageSession = summary.TotalDuration / time.Duration(summary.LaunchCount)
	}

	var maxDaily time.Duration
	for _, b := range daily {
		if b.Duration > maxDaily {
			maxDaily = b.Duration
		}
	}
	for k, b := range daily {
		b.Level = activityLevel(b.Duration, maxDaily)
		daily[k] = b
	}

	years := make([]int, 0, len(yearSet))
	for y := range yearSet {
		years = append(years, y)
	}
	sort.Ints(years)

	return Snapshot{
		Now:      now,
		Location: loc,
		Summary:  summary,
		Sessions: copied,
		Daily:    daily,
		Years:    years,
	}
}

// RecentDays returns `days` consecutive local days ending on s.Now's local date.
func (s Snapshot) RecentDays(days int) []DayBucket {
	if days <= 0 {
		return nil
	}
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	nowLocal := s.Now.In(loc)
	y, m, d := nowLocal.Date()
	out := make([]DayBucket, days)
	var maxDur time.Duration
	for i := 0; i < days; i++ {
		day := time.Date(y, m, d-(days-1-i), 0, 0, 0, 0, loc)
		key := day.Format(dateLayout)
		if b, ok := s.Daily[key]; ok {
			out[i] = b
		} else {
			out[i] = DayBucket{
				Date:    key,
				Year:    day.Year(),
				Month:   day.Month(),
				Day:     day.Day(),
				Weekday: day.Weekday(),
			}
		}
		if out[i].Duration > maxDur {
			maxDur = out[i].Duration
		}
	}
	for i := range out {
		out[i].Level = activityLevel(out[i].Duration, maxDur)
	}
	return out
}

// MonthGrid returns every calendar day in (year, month) in local time.
func (s Snapshot) MonthGrid(year int, month time.Month) []DayBucket {
	if year <= 0 || month < time.January || month > time.December {
		return nil
	}
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	first := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	nextMonth := first.AddDate(0, 1, 0)
	var out []DayBucket
	var maxDur time.Duration
	for cur := first; cur.Before(nextMonth); cur = cur.AddDate(0, 0, 1) {
		key := cur.Format(dateLayout)
		var b DayBucket
		if existing, ok := s.Daily[key]; ok {
			b = existing
		} else {
			b = DayBucket{
				Date:    key,
				Year:    cur.Year(),
				Month:   cur.Month(),
				Day:     cur.Day(),
				Weekday: cur.Weekday(),
			}
		}
		if b.Duration > maxDur {
			maxDur = b.Duration
		}
		out = append(out, b)
	}
	for i := range out {
		out[i].Level = activityLevel(out[i].Duration, maxDur)
	}
	return out
}

// YearHeatmap returns every calendar day of year (365 or 366 entries) with
// intensity tiers (0..4) scaled to that year's maximum daily duration.
func (s Snapshot) YearHeatmap(year int) []DayBucket {
	if year <= 0 {
		return nil
	}
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	first := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
	nextYear := time.Date(year+1, time.January, 1, 0, 0, 0, 0, loc)
	out := make([]DayBucket, 0, 366)
	var maxDur time.Duration
	for cur := first; cur.Before(nextYear); cur = cur.AddDate(0, 0, 1) {
		key := cur.Format(dateLayout)
		var b DayBucket
		if existing, ok := s.Daily[key]; ok {
			b = existing
		} else {
			b = DayBucket{
				Date:    key,
				Year:    cur.Year(),
				Month:   cur.Month(),
				Day:     cur.Day(),
				Weekday: cur.Weekday(),
			}
		}
		if b.Duration > maxDur {
			maxDur = b.Duration
		}
		out = append(out, b)
	}
	for i := range out {
		out[i].Level = activityLevel(out[i].Duration, maxDur)
	}
	return out
}

func activityLevel(d, maxDur time.Duration) uint8 {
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
