// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"fmt"
	"time"
)

// OverlayPlayTime opens the centered playtime statistics & records dialog.
const OverlayPlayTime Overlay = 45

// PlayTimeTab selects the active view inside the playtime statistics dialog.
type PlayTimeTab uint8

const (
	PlayTimeTabOverview PlayTimeTab = iota
	PlayTimeTabRecords
)

// PlayTimeChartRange selects the bar-chart window.
type PlayTimeChartRange uint8

const (
	PlayTimeRange7Days PlayTimeChartRange = iota
	PlayTimeRange30Days
)

// PlayTimeCalendarMode switches between the yearly activity heatmap and monthly calendar.
type PlayTimeCalendarMode uint8

const (
	PlayTimeCalHeatmap PlayTimeCalendarMode = iota
	PlayTimeCalMonth
)

// PlayTimeExportFormat selects the output file format when exporting playtime history.
type PlayTimeExportFormat uint8

const (
	PlayTimeExportJSON PlayTimeExportFormat = iota
	PlayTimeExportCSV
)

const (
	PlayTimeLoad EventKind = 520 + iota
	PlayTimeLoaded
	PlayTimeLoadFailed
	PlayTimeOpen
	PlayTimeSelectTab
	PlayTimeSelectChartRange
	PlayTimeSelectCalendarMode
	PlayTimeStepPeriod
	PlayTimeSelectDate
	PlayTimeRequestDelete
	PlayTimeConfirmDelete
	PlayTimeCancelDelete
	PlayTimeDeleted
	PlayTimeDeleteFailed
	PlayTimeRequestExport
	PlayTimeExportPicked
	PlayTimeExported
	PlayTimeExportFailed
	PlayTimeClearNotice
)

const (
	PlayTimeUndo EventKind = 560 + iota
	PlayTimeRestored
	PlayTimeExpire
)

const (
	EffectPlayTimeLoad EffectKind = 520 + iota
	EffectPlayTimeDelete
	EffectPlayTimePickExport
	EffectPlayTimeExport
	EffectPlayTimeUndo
)

// PlayTimePayload carries scalar inputs for playtime events.
type PlayTimePayload struct {
	UndoUntil    time.Time
	SessionID    int64
	Tab          PlayTimeTab
	ChartRange   PlayTimeChartRange
	CalendarMode PlayTimeCalendarMode
	ExportFormat PlayTimeExportFormat
	Year         int
	Month        int
	Step         int
	Date         string
	Running      bool
	StartedAt    time.Time
}

// PlayTimeEffectData carries parameters for playtime side effects.
type PlayTimeEffectData struct {
	SessionID    int64
	Year         int
	Month        int
	ExportFormat PlayTimeExportFormat
	Path         string
}

// PlayTimeState holds comparable UI-thread playtime state inside Model.
type PlayTimeState struct {
	Loaded          bool
	Loading         bool
	Busy            bool
	Error           string
	Notice          string
	NoticeIsError   bool
	LoadRequest     uint64
	ActionRequest   uint64
	Tab             PlayTimeTab
	ChartRange      PlayTimeChartRange
	CalendarMode    PlayTimeCalendarMode
	SelectedYear    int
	SelectedMonth   int // 1..12
	SelectedDate    string
	ConfirmDeleteID int64
	UndoID          int64
	UndoUntil       time.Time
	ExportFormat    PlayTimeExportFormat
	ActiveRunning   bool
	ActiveStartedAt time.Time
}

func reducePlayTime(m Model, e Event) (Model, []Effect, bool) {
	if e.Kind == Dismiss && m.Overlay == OverlayPlayTime {
		if m.PlayTime.ConfirmDeleteID != 0 {
			m.PlayTime.ConfirmDeleteID = 0
			return m, nil, true
		}
		m.Overlay = NoOverlay
		m.PlayTime.Error = ""
		m.PlayTime.Notice = ""
		m.PlayTime.NoticeIsError = false
		return m, nil, true
	}
	if e.Kind < PlayTimeLoad || e.Kind > PlayTimeClearNotice && (e.Kind < PlayTimeUndo || e.Kind > PlayTimeExpire) {
		return m, nil, false
	}

	p := &m.PlayTime
	ensurePeriod := func(now time.Time) {
		if p.SelectedYear > 0 && p.SelectedMonth >= 1 && p.SelectedMonth <= 12 {
			return
		}
		if now.IsZero() {
			return
		}
		p.SelectedYear = now.Year()
		p.SelectedMonth = int(now.Month())
	}
	requestLoad := func() Effect {
		p.LoadRequest++
		p.Loading = true
		p.Error = ""
		return Effect{
			Kind:  EffectPlayTimeLoad,
			Token: p.LoadRequest,
			PlayTime: PlayTimeEffectData{
				Year:  p.SelectedYear,
				Month: p.SelectedMonth,
			},
		}
	}

	switch e.Kind {
	case PlayTimeLoad:
		ensurePeriod(e.Now)
		return m, []Effect{requestLoad()}, true
	case PlayTimeLoaded:
		if e.Token != p.LoadRequest {
			break
		}
		if !p.Busy && e.PlayTime.SessionID > 0 && e.PlayTime.UndoUntil.After(e.Now) && e.PlayTime.UndoUntil.After(p.UndoUntil) {
			p.UndoID, p.UndoUntil = e.PlayTime.SessionID, e.PlayTime.UndoUntil
			if p.Notice == "" {
				p.Notice = "已删除该条游玩记录"
			}
		}
		p.Loaded = true
		p.Loading = false
		p.Error = ""
		p.ActiveRunning = e.PlayTime.Running
		p.ActiveStartedAt = e.PlayTime.StartedAt
		if p.SelectedYear == 0 && e.PlayTime.Year > 0 {
			p.SelectedYear = e.PlayTime.Year
		}
		if (p.SelectedMonth < 1 || p.SelectedMonth > 12) && e.PlayTime.Month >= 1 && e.PlayTime.Month <= 12 {
			p.SelectedMonth = e.PlayTime.Month
		}
	case PlayTimeLoadFailed:
		if e.Token != p.LoadRequest {
			break
		}
		p.Loading = false
		p.Error = e.Message
		if p.Error == "" {
			p.Error = "未能读取游戏时长记录。"
		}
	case PlayTimeOpen:
		if m.Overlay != NoOverlay {
			break
		}
		ensurePeriod(e.Now)
		m.Overlay = OverlayPlayTime
		p.ConfirmDeleteID = 0
		p.Notice = ""
		if p.UndoID > 0 && e.Now.Before(p.UndoUntil) {
			p.Notice = "已删除该条游玩记录"
		}
		p.NoticeIsError = false
		return m, []Effect{requestLoad()}, true
	case PlayTimeSelectTab:
		if m.Overlay != OverlayPlayTime || e.PlayTime.Tab > PlayTimeTabRecords {
			break
		}
		p.Tab = e.PlayTime.Tab
		p.ConfirmDeleteID = 0
	case PlayTimeSelectChartRange:
		if m.Overlay != OverlayPlayTime || e.PlayTime.ChartRange > PlayTimeRange30Days {
			break
		}
		p.ChartRange = e.PlayTime.ChartRange
		p.SelectedDate = ""
	case PlayTimeSelectCalendarMode:
		if m.Overlay != OverlayPlayTime || e.PlayTime.CalendarMode > PlayTimeCalMonth {
			break
		}
		ensurePeriod(e.Now)
		if p.CalendarMode != e.PlayTime.CalendarMode {
			p.CalendarMode = e.PlayTime.CalendarMode
			p.SelectedDate = ""
			return m, []Effect{requestLoad()}, true
		}
	case PlayTimeStepPeriod:
		if m.Overlay != OverlayPlayTime || e.PlayTime.Step == 0 {
			break
		}
		ensurePeriod(e.Now)
		if p.SelectedYear == 0 {
			break
		}
		step := 1
		if e.PlayTime.Step < 0 {
			step = -1
		}
		if p.CalendarMode == PlayTimeCalHeatmap {
			nextYear := p.SelectedYear + step
			if nextYear < 2000 || nextYear > 2100 {
				break
			}
			p.SelectedYear = nextYear
		} else {
			month := p.SelectedMonth + step
			year := p.SelectedYear
			if month < 1 {
				month = 12
				year--
			} else if month > 12 {
				month = 1
				year++
			}
			if year < 2000 || year > 2100 {
				break
			}
			p.SelectedYear = year
			p.SelectedMonth = month
		}
		p.SelectedDate = ""
		return m, []Effect{requestLoad()}, true
	case PlayTimeSelectDate:
		if m.Overlay != OverlayPlayTime {
			break
		}
		if p.SelectedDate == e.PlayTime.Date {
			p.SelectedDate = ""
		} else {
			p.SelectedDate = e.PlayTime.Date
		}
	case PlayTimeRequestDelete:
		if m.Overlay != OverlayPlayTime || p.Busy || e.PlayTime.SessionID <= 0 {
			break
		}
		p.ConfirmDeleteID = e.PlayTime.SessionID
		p.Notice = ""
		p.NoticeIsError = false
	case PlayTimeCancelDelete:
		p.ConfirmDeleteID = 0
	case PlayTimeConfirmDelete:
		if m.Overlay != OverlayPlayTime || p.Busy || p.ConfirmDeleteID <= 0 {
			break
		}
		id := p.ConfirmDeleteID
		p.ConfirmDeleteID = 0
		p.Busy = true
		p.Notice = ""
		p.NoticeIsError = false
		p.ActionRequest++
		return m, []Effect{{
			Kind:  EffectPlayTimeDelete,
			Token: p.ActionRequest,
			PlayTime: PlayTimeEffectData{
				SessionID: id,
			},
		}}, true
	case PlayTimeExpire:
		if p.UndoID != 0 && !e.Now.Before(p.UndoUntil) {
			p.UndoID = 0
		}
	case PlayTimeUndo:
		if m.Overlay != OverlayPlayTime || p.Busy || p.UndoID <= 0 || e.Now.IsZero() || !e.Now.Before(p.UndoUntil) {
			break
		}
		p.ActionRequest++
		p.Busy = true
		return m, []Effect{{Kind: EffectPlayTimeUndo, Token: p.ActionRequest, PlayTime: PlayTimeEffectData{SessionID: p.UndoID}}}, true
	case PlayTimeRestored:
		if !p.Busy || e.Token != p.ActionRequest {
			break
		}
		p.Busy = false
		p.UndoID = 0
		p.Notice = "已恢复游玩记录"
		p.NoticeIsError = false
		return m, []Effect{requestLoad()}, true
	case PlayTimeDeleted:
		if !p.Busy || e.Token != p.ActionRequest {
			break
		}
		p.Busy = false
		p.UndoID = e.PlayTime.SessionID
		p.UndoUntil = e.Now.Add(10 * time.Second)
		p.Notice = "已删除该条游玩记录"
		p.NoticeIsError = false
		return m, []Effect{requestLoad()}, true
	case PlayTimeDeleteFailed:
		if e.Token != p.ActionRequest {
			break
		}
		p.Busy = false
		p.Notice = e.Message
		if p.Notice == "" {
			p.Notice = "未能删除该条游玩记录。"
		}
		p.NoticeIsError = true
	case PlayTimeRequestExport:
		if m.Overlay != OverlayPlayTime || p.Busy || e.PlayTime.ExportFormat > PlayTimeExportCSV {
			break
		}
		p.Busy = true
		p.ExportFormat = e.PlayTime.ExportFormat
		p.Notice = ""
		p.NoticeIsError = false
		p.ActionRequest++
		return m, []Effect{{
			Kind:  EffectPlayTimePickExport,
			Token: p.ActionRequest,
			PlayTime: PlayTimeEffectData{
				ExportFormat: p.ExportFormat,
			},
		}}, true
	case PlayTimeExportPicked:
		if e.Token != p.ActionRequest {
			break
		}
		if e.Path == "" {
			p.Busy = false
			break
		}
		return m, []Effect{{
			Kind:  EffectPlayTimeExport,
			Token: p.ActionRequest,
			PlayTime: PlayTimeEffectData{
				ExportFormat: p.ExportFormat,
				Path:         e.Path,
			},
		}}, true
	case PlayTimeExported:
		if e.Token != p.ActionRequest {
			break
		}
		p.Busy = false
		p.Notice = "已导出游戏时长记录"
		p.NoticeIsError = false
	case PlayTimeExportFailed:
		if e.Token != p.ActionRequest {
			break
		}
		p.Busy = false
		p.Notice = e.Message
		if p.Notice == "" {
			p.Notice = "未能导出游戏时长记录。"
		}
		p.NoticeIsError = true
	case PlayTimeClearNotice:
		p.Error = ""
		p.Notice = ""
		p.NoticeIsError = false
	}
	return m, nil, true
}

// FormatPlayTimePill renders a compact duration for the Home command-deck pill.
func FormatPlayTimePill(d time.Duration, translate func(string) string) string {
	if d <= 0 {
		return translate("0 分钟")
	}
	if d < time.Minute {
		return translate("< 1 分钟")
	}
	if d < time.Hour {
		return fmt.Sprintf(translate("%d 分钟"), int(d/time.Minute))
	}
	hours := d.Hours()
	if hours >= 100 {
		return fmt.Sprintf(translate("%d 小时"), int(hours))
	}
	tenths := int(hours*10 + 0.0001)
	if tenths%10 == 0 {
		return fmt.Sprintf(translate("%d 小时"), tenths/10)
	}
	return fmt.Sprintf(translate("%.1f 小时"), float64(tenths)/10)
}

// FormatPlayTimeLive renders live running elapsed duration.
func FormatPlayTimeLive(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int(d / time.Second)
	if totalSec < 3600 {
		return fmt.Sprintf("%02d:%02d", totalSec/60, totalSec%60)
	}
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	return fmt.Sprintf("%dh %02dm", h, m)
}

// FormatPlayTimeFull 按当前语言格式化时长。
func FormatPlayTimeFull(d time.Duration, translate func(string) string) string {
	if d <= 0 {
		return translate("0 分钟")
	}
	mins := int(d / time.Minute)
	if mins == 0 {
		return translate("< 1 分钟")
	}
	h, m := mins/60, mins%60
	if h == 0 {
		return fmt.Sprintf(translate("%d 分钟"), m)
	}
	if m == 0 {
		return fmt.Sprintf(translate("%d 小时"), h)
	}
	return fmt.Sprintf(translate("%d 小时 %d 分钟"), h, m)
}

// FormatPlayTimeShort renders compact chart/calendar cell labels.
func FormatPlayTimeShort(d time.Duration) string {
	if d <= 0 {
		return "0m"
	}
	mins := int(d / time.Minute)
	if mins == 0 {
		return "<1m"
	}
	h, m := mins/60, mins%60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}
