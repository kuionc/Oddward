// SPDX-License-Identifier: GPL-3.0-or-later

package state

// VoicePackStatus 表示某套语音包在界面上的状态。
type VoicePackStatus uint8

const (
	VoiceStatusUnknown VoicePackStatus = iota
	VoiceStatusNotInstalled
	VoiceStatusInstalled
	VoiceStatusActive
	VoiceStatusNeedsUpdate
	VoiceStatusDownloading
	VoiceStatusVerifying
	VoiceStatusCommitting
	VoiceStatusSwitching
	VoiceStatusFailed
	VoiceStatusUnavailable
)

// VoicePackPhase 表示当前活跃语音包任务的阶段。
type VoicePackPhase uint8

const (
	VoicePhaseIdle VoicePackPhase = iota
	VoicePhaseDownloading
	VoicePhaseVerifying
	VoicePhaseCommitting
	VoicePhaseSwitching
	VoicePhasePaused
)

// VoicePackAction 表示当前活跃任务的类型。
type VoicePackAction uint8

const (
	VoiceActionNone VoicePackAction = iota
	VoiceActionDownload
	VoiceActionSwitch
)

// 语音包事件编号段（540+，与 storage 500 / playtime 520 互不重叠）。
const (
	VoicePackLoad EventKind = 540 + iota
	VoicePackLoaded
	VoicePackLoadFailed
	VoicePackDownloadRequest
	VoicePackProgressEvent
	VoicePackPause
	VoicePackCancel
	VoicePackSwitchRequest
	VoicePackCompleted
	VoicePackFailed
	VoicePackToggleDetails
)

// 语音包副作用编号段（540+）。
const (
	EffectVoicePackLoad EffectKind = 540 + iota
	EffectVoicePackDownload
	EffectVoicePackPause
	EffectVoicePackCancel
	EffectVoicePackSwitch
)

// VoicePackItem 保存单个语音语言的真实对账数据。
type VoicePackItem struct {
	Language            string
	Name                string
	Status              VoicePackStatus
	TotalBytes          int64
	InstalledBytes      int64
	DownloadBytes       int64
	MissingFiles        int
	CorruptFiles        int
	ExcludedFiles       int
	BlockedByDeleteList bool
	Active              bool
	Note                string
}

// VoicePackSnapshot 为后台对账返回给纯状态机的不可变值快照。
type VoicePackSnapshot struct {
	Root             string
	CurrentCulture   string
	SettingsWritable bool
	SettingsError    string
	CatalogError     string
	DeleteListError  string
	RecoveryError    string
	GameRunning      bool
	OfficialRunning  bool
	Items            [4]VoicePackItem
}

// VoicePackPayload 携带语音包事件的标量与定长数组载荷，保证 Model 可比较。
type VoicePackPayload struct {
	Language    string
	SwitchAfter bool
	Phase       VoicePackPhase
	Downloaded  int64
	Total       int64
	Rate        int64
	ETASecs     int32
	Snapshot    VoicePackSnapshot
	HasSnapshot bool
}

// VoicePackEffectData 携带语音包副作用参数。
type VoicePackEffectData struct {
	Language    string
	SwitchAfter bool
}

// VoicePackState 保存「游戏设置 → 语音包」子状态。
type VoicePackState struct {
	DetailsOpen      bool
	Root             string
	Loading          bool
	Loaded           bool
	Busy             bool
	Action           VoicePackAction
	ActiveLang       string
	SwitchAfter      bool
	Phase            VoicePackPhase
	Downloaded       int64
	Total            int64
	Rate             int64
	ETASecs          int32
	CurrentCulture   string
	SettingsWritable bool
	SettingsError    string
	CatalogError     string
	DeleteListError  string
	RecoveryError    string
	GameRunning      bool
	OfficialRunning  bool
	Token            uint64
	Error            string
	Notice           string
	Items            [4]VoicePackItem
}

// InitialVoicePackState 返回默认四语言占位状态。
func InitialVoicePackState() VoicePackState {
	return VoicePackState{
		Items: [4]VoicePackItem{
			{Language: "zh", Name: "中文"},
			{Language: "ja", Name: "日语"},
			{Language: "en", Name: "英语"},
			{Language: "ko", Name: "韩语"},
		},
	}
}

// VoicePackItemView 为单个语言行的只读展示投影。
type VoicePackItemView struct {
	Language                   string
	Name                       string
	Status                     VoicePackStatus
	StatusText                 string
	TotalBytes                 int64
	InstalledBytes             int64
	DownloadBytes              int64
	Active                     bool
	CanDownload                bool
	CanDownloadAndSwitch       bool
	CanSwitch                  bool
	CanPause                   bool
	CanResume                  bool
	CanCancel                  bool
	DownloadLabel              string
	MissingFiles, CorruptFiles int
	Note                       string
}

// VoicePackPresentation 汇总整个语音包卡片的只读展示投影。
type VoicePackPresentation struct {
	CanMutate      bool
	BlockedReason  string
	SettingsNotice string
	CurrentCulture string
	Items          [4]VoicePackItemView
}

func (s *VoicePackState) findItem(lang string) int {
	for i := range s.Items {
		if s.Items[i].Language == lang {
			return i
		}
	}
	return -1
}

func (s *VoicePackState) applySnapshot(snap VoicePackSnapshot) {
	s.Root = snap.Root
	s.Loaded = true
	s.Loading = false
	s.CurrentCulture = snap.CurrentCulture
	s.SettingsWritable = snap.SettingsWritable
	s.SettingsError = snap.SettingsError
	s.CatalogError = snap.CatalogError
	s.DeleteListError = snap.DeleteListError
	s.RecoveryError = snap.RecoveryError
	s.GameRunning = snap.GameRunning
	s.OfficialRunning = snap.OfficialRunning
	s.Items = snap.Items
}

func voicePackCanMutate(s VoicePackState) (bool, string) {
	switch {
	case s.RecoveryError != "":
		return false, s.RecoveryError
	case s.CatalogError != "":
		return false, s.CatalogError
	case s.DeleteListError != "":
		return false, s.DeleteListError
	case s.OfficialRunning:
		return false, "官方启动器正在运行，请退出后再下载或切换语音包。"
	case s.GameRunning:
		return false, "游戏正在运行，请先退出游戏后再提交或切换语音包。"
	case !s.Loaded:
		return false, ""
	default:
		return true, ""
	}
}

func reduceVoicePack(m Model, e Event) (Model, []Effect, bool) {
	s := &m.VoicePack
	switch e.Kind {
	case VoicePackToggleDetails:
		if m.Overlay == GameSettings && m.Managed.Root != "" && (!s.Busy || !s.DetailsOpen) {
			s.DetailsOpen = !s.DetailsOpen
		}
		return m, nil, true
	case VoicePackLoad:
		root := e.Path
		if root == "" {
			root = m.Managed.Root
		}
		if root == "" {
			*s = InitialVoicePackState()
			return m, nil, true
		}
		if s.Busy {
			return m, nil, true
		}
		if s.Root != root {
			*s = InitialVoicePackState()
			s.Root = root
		}
		s.Token++
		s.Loading = true
		s.Error = ""
		return m, []Effect{{Kind: EffectVoicePackLoad, Path: root, Token: s.Token}}, true

	case VoicePackLoaded:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.applySnapshot(e.VoicePack.Snapshot)
		s.Error = ""
		return m, nil, true

	case VoicePackLoadFailed:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Loading = false
		s.Error = e.Message
		return m, nil, true

	case VoicePackDownloadRequest:
		if s.Busy {
			return m, nil, true
		}
		canMutate, _ := voicePackCanMutate(*s)
		if !canMutate {
			return m, nil, true
		}
		idx := s.findItem(e.VoicePack.Language)
		if idx < 0 || s.Items[idx].BlockedByDeleteList || s.Items[idx].Status == VoiceStatusUnavailable {
			return m, nil, true
		}
		switchAfter := e.VoicePack.SwitchAfter && s.SettingsWritable
		s.Token++
		s.Busy = true
		s.Action = VoiceActionDownload
		s.ActiveLang = e.VoicePack.Language
		s.SwitchAfter = switchAfter
		s.Phase = VoicePhaseDownloading
		s.Downloaded = 0
		s.Total = s.Items[idx].DownloadBytes
		s.Rate = 0
		s.ETASecs = 0
		s.Error = ""
		s.Notice = ""
		s.Items[idx].Status = VoiceStatusDownloading
		return m, []Effect{{
			Kind:  EffectVoicePackDownload,
			Path:  s.Root,
			Token: s.Token,
			VoicePack: VoicePackEffectData{
				Language:    e.VoicePack.Language,
				SwitchAfter: switchAfter,
			},
		}}, true

	case VoicePackProgressEvent:
		if e.Token == 0 || e.Token != s.Token || !s.Busy {
			return m, nil, true
		}
		s.Phase = e.VoicePack.Phase
		s.Downloaded = e.VoicePack.Downloaded
		s.Total = e.VoicePack.Total
		s.Rate = e.VoicePack.Rate
		s.ETASecs = e.VoicePack.ETASecs
		if idx := s.findItem(s.ActiveLang); idx >= 0 {
			switch e.VoicePack.Phase {
			case VoicePhaseDownloading:
				s.Items[idx].Status = VoiceStatusDownloading
			case VoicePhaseVerifying:
				s.Items[idx].Status = VoiceStatusVerifying
			case VoicePhaseCommitting:
				s.Items[idx].Status = VoiceStatusCommitting
			case VoicePhaseSwitching:
				s.Items[idx].Status = VoiceStatusSwitching
			}
		}
		return m, nil, true

	case VoicePackPause:
		if !s.Busy || s.Action != VoiceActionDownload || s.Phase != VoicePhaseDownloading {
			return m, nil, true
		}
		s.Token++
		s.Busy = false
		s.Phase = VoicePhasePaused
		s.Rate = 0
		s.ETASecs = 0
		s.Notice = "已暂停下载，可随时继续（已验证分块会复用）。"
		return m, []Effect{{Kind: EffectVoicePackPause, Path: s.Root, Token: s.Token}}, true

	case VoicePackCancel:
		if s.ActiveLang == "" || (s.Action != VoiceActionDownload && !s.Busy) {
			return m, nil, true
		}
		prevLang := s.ActiveLang
		s.Token++
		s.Busy = false
		s.Action = VoiceActionNone
		s.ActiveLang = ""
		s.SwitchAfter = false
		s.Phase = VoicePhaseIdle
		s.Downloaded = 0
		s.Total = 0
		s.Rate = 0
		s.ETASecs = 0
		s.Notice = "已取消语音包任务。"
		if idx := s.findItem(prevLang); idx >= 0 && s.Items[idx].Status == VoiceStatusDownloading {
			if s.Items[idx].InstalledBytes > 0 {
				s.Items[idx].Status = VoiceStatusNeedsUpdate
			} else {
				s.Items[idx].Status = VoiceStatusNotInstalled
			}
		}
		return m, []Effect{{Kind: EffectVoicePackCancel, Path: s.Root, Token: s.Token}}, true

	case VoicePackSwitchRequest:
		if s.Busy || !s.SettingsWritable {
			return m, nil, true
		}
		canMutate, _ := voicePackCanMutate(*s)
		if !canMutate {
			return m, nil, true
		}
		idx := s.findItem(e.VoicePack.Language)
		if idx < 0 || s.Items[idx].BlockedByDeleteList || s.Items[idx].Status != VoiceStatusInstalled {
			return m, nil, true
		}
		s.Token++
		s.Busy = true
		s.Action = VoiceActionSwitch
		s.ActiveLang = e.VoicePack.Language
		s.Phase = VoicePhaseSwitching
		s.Error = ""
		s.Notice = ""
		s.Items[idx].Status = VoiceStatusSwitching
		return m, []Effect{{
			Kind:      EffectVoicePackSwitch,
			Path:      s.Root,
			Token:     s.Token,
			VoicePack: VoicePackEffectData{Language: e.VoicePack.Language},
		}}, true

	case VoicePackCompleted:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Busy = false
		s.Action = VoiceActionNone
		s.ActiveLang = ""
		s.SwitchAfter = false
		s.Phase = VoicePhaseIdle
		s.Downloaded = 0
		s.Total = 0
		s.Rate = 0
		s.ETASecs = 0
		s.Error = ""
		s.Notice = e.Message
		if e.VoicePack.HasSnapshot {
			s.applySnapshot(e.VoicePack.Snapshot)
		}
		return m, nil, true

	case VoicePackFailed:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		prevLang := s.ActiveLang
		s.Busy = false
		s.Action = VoiceActionNone
		s.ActiveLang = ""
		s.SwitchAfter = false
		s.Phase = VoicePhaseIdle
		s.Rate = 0
		s.ETASecs = 0
		s.Error = e.Message
		if e.VoicePack.HasSnapshot {
			s.applySnapshot(e.VoicePack.Snapshot)
		} else if idx := s.findItem(prevLang); idx >= 0 {
			s.Items[idx].Status = VoiceStatusFailed
		}
		return m, nil, true
	}
	return m, nil, false
}

// PresentVoicePack 将语音包状态投影为界面可直接消费的只读视图。
func PresentVoicePack(m Model) VoicePackPresentation {
	s := m.VoicePack
	canMutate, blocked := voicePackCanMutate(s)
	out := VoicePackPresentation{
		CanMutate:      canMutate && !s.Busy,
		BlockedReason:  blocked,
		SettingsNotice: s.SettingsError,
		CurrentCulture: s.CurrentCulture,
	}
	if s.CurrentCulture == "" && s.SettingsError == "" && s.Loaded {
		out.SettingsNotice = "未能识别当前语音语言。"
	}
	for i, item := range s.Items {
		v := VoicePackItemView{
			Language:       item.Language,
			Name:           item.Name,
			Status:         item.Status,
			TotalBytes:     item.TotalBytes,
			InstalledBytes: item.InstalledBytes,
			DownloadBytes:  item.DownloadBytes,
			Active:         item.Active,
			MissingFiles:   item.MissingFiles,
			CorruptFiles:   item.CorruptFiles,
			Note:           item.Note,
		}
		isPausedTarget := s.Phase == VoicePhasePaused && s.ActiveLang == item.Language && !s.Busy
		if s.CatalogError != "" {
			v.Status = VoiceStatusUnavailable
			v.StatusText = "不可用"
			out.Items[i] = v
			continue
		}
		if item.BlockedByDeleteList {
			v.Status = VoiceStatusUnavailable
			v.StatusText = "已标记删除"
			v.Note = "已被游戏标记为删除，请先在游戏内资源管理恢复。"
			out.Items[i] = v
			continue
		}
		if isPausedTarget {
			v.StatusText = "已暂停"
			v.CanResume = canMutate
			v.CanCancel = true
			v.DownloadLabel = "继续"
			out.Items[i] = v
			continue
		}
		switch item.Status {
		case VoiceStatusUnknown:
			v.StatusText = "等待读取"
		case VoiceStatusNotInstalled:
			v.StatusText = "未安装"
			v.DownloadLabel = "下载"
			v.CanDownload = canMutate && !s.Busy
			v.CanDownloadAndSwitch = v.CanDownload && s.SettingsWritable
		case VoiceStatusNeedsUpdate:
			v.StatusText = "需更新"
			v.DownloadLabel = "更新"
			v.CanDownload = canMutate && !s.Busy
			v.CanDownloadAndSwitch = v.CanDownload && s.SettingsWritable
		case VoiceStatusInstalled:
			v.StatusText = "已安装"
			v.CanSwitch = canMutate && !s.Busy && s.SettingsWritable
		case VoiceStatusActive:
			v.StatusText = "使用中"
		case VoiceStatusDownloading:
			v.StatusText = "下载中"
			v.CanPause = s.Busy && s.ActiveLang == item.Language
			v.CanCancel = s.Busy && s.ActiveLang == item.Language
		case VoiceStatusVerifying:
			v.StatusText = "校验中"
		case VoiceStatusCommitting:
			v.StatusText = "提交中"
		case VoiceStatusSwitching:
			v.StatusText = "切换中"
		case VoiceStatusFailed:
			v.StatusText = "失败"
			v.DownloadLabel = "重试"
			v.CanDownload = canMutate && !s.Busy
			v.CanDownloadAndSwitch = v.CanDownload && s.SettingsWritable
		case VoiceStatusUnavailable:
			v.StatusText = "不可用"
		}
		out.Items[i] = v
	}
	return out
}
