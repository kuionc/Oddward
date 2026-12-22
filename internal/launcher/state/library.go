// SPDX-License-Identifier: GPL-3.0-or-later

package state

const (
	LibraryMigrate EventKind = 1300 + iota
	LibraryWorld
	LibraryUsage
	LibraryProbe
	LibraryPicked
	LibraryConfirm
	LibraryProgress
	LibraryFinished
	LibraryCancel
	LibraryScreenshots
)

const (
	PickLibraryTarget EffectKind = 1300 + iota
	RunLibraryTask
	StopLibraryTask
	ShowScreenshotFolder
)

type LibraryResult struct {
	Logical, Allocated [5]int64
	Services           [4]bool
	Reuse, Download    int64
}

type LibraryState struct {
	Task                                       EventKind
	Token                                      uint64
	Source, Target, Message                    string
	Busy, Picking, Confirm, Applying, Stopping bool
	Done, Total                                int64
	Result                                     LibraryResult
	Completed                                  bool
}

func (l LibraryState) DialogOpen() bool {
	return !l.Busy && (l.Confirm || l.Task == LibraryUsage && l.Completed)
}

// 迁移期间不允许定位、启动或对同一目录发起其他写操作。
func (l LibraryState) blocks(e Event) bool {
	if !l.Busy || l.Task == LibraryProbe || l.Task == LibraryScreenshots || l.Task == LibraryUsage {
		return false
	}
	switch e.Kind {
	case Primary, OpenOverlay, OpenInstallPath, ManagedBrowse, ManagedSelectPath, ManagedAcceptLaunch,
		DownloadRequest, DownloadResume, DownloadConfirm, DownloadSwitchBranchRequest, DownloadRecoverRequest,
		DownloadRecoveryScanRequest, DownloadOfferPollRequest, InstallAdoptRequest, InstallLocateRequest, InstallVerifyRequest,
		PreloadRequest, PreloadApplyRequest, PreloadDiscardRequest, PreloadReconcileRequest, PreloadCheckRequest,
		VoicePackDownloadRequest, VoicePackSwitchRequest:
		return true
	case RequestQuit, ConfirmExit, Dismiss:
		return l.Applying
	}
	return false
}

func LibraryAvailable(m Model, task EventKind) bool {
	if m.Library.Busy {
		return false
	}
	if task == LibraryProbe {
		return m.Page == LauncherSettings && m.SettingsSection == SettingsNetwork
	}
	if m.Overlay != GameSettings || !m.NormalMode || task != LibraryWorld && m.Managed.Root == "" {
		return false
	}
	if task == LibraryUsage || task == LibraryScreenshots {
		return true
	}
	return DownloadWriteBlocked(m) == "" && !downloadUnfinished(m.Download) && !m.VoicePack.Busy && !m.Download.SettingsSaving
}

func reduceLibrary(m Model, e Event) (Model, []Effect) {
	l := &m.Library
	start := func(kind EffectKind) (Model, []Effect) {
		l.Token++
		l.Busy = true
		l.Confirm = false
		l.Completed = false
		l.Done, l.Total = 0, 0
		l.Message = ""
		return m, []Effect{{Kind: kind, Token: l.Token, Path: l.Target, Confirmed: l.Applying, LibraryTask: l.Task, Source: l.Source}}
	}
	switch e.Kind {
	case LibraryMigrate, LibraryWorld, LibraryUsage, LibraryProbe, LibraryScreenshots:
		if !LibraryAvailable(m, e.Kind) {
			break
		}
		*l = LibraryState{Task: e.Kind, Token: l.Token, Source: m.Managed.Root}
		if e.Kind == LibraryMigrate || e.Kind == LibraryWorld {
			l.Picking = true
			return start(PickLibraryTarget)
		}
		return start(RunLibraryTask)
	case LibraryPicked:
		if !l.Picking || !l.Busy || e.Token != l.Token {
			break
		}
		l.Picking, l.Busy = false, false
		if e.Path == "" || e.Message != "" || l.Stopping || m.Overlay != GameSettings {
			l.Message = e.Message
			break
		}
		if SameManagedRoot(e.Path, l.Source) {
			l.Message = "请选择独立的目标目录"
			break
		}
		l.Target = e.Path
		if l.Task == LibraryWorld {
			return start(RunLibraryTask)
		}
		l.Confirm = true
	case LibraryConfirm:
		if !l.Confirm || !LibraryAvailable(m, l.Task) || l.Source != m.Managed.Root {
			break
		}
		l.Applying = true
		return start(RunLibraryTask)
	case LibraryProgress:
		if l.Busy && e.Token == l.Token && !l.Stopping {
			l.Done, l.Total = e.Downloaded, e.Total
		}
	case LibraryCancel:
		if l.Busy && !l.Stopping {
			l.Stopping = true
			return m, []Effect{{Kind: StopLibraryTask, Token: l.Token}}
		}
		if !l.Busy {
			*l = LibraryState{Token: l.Token}
		}
	case LibraryFinished:
		if !l.Busy || l.Picking || e.Token != l.Token {
			break
		}
		if l.Task == LibraryUsage && (l.Stopping || m.Overlay != GameSettings || m.Managed.Root != l.Source) {
			*l = LibraryState{Token: l.Token}
			break
		}
		l.Busy = false
		l.Message = e.Message
		l.Result = e.LibraryResult
		if l.Message != "" {
			break
		}
		l.Completed = true
		switch l.Task {
		case LibraryMigrate:
			if !l.Applying || l.Source != m.Managed.Root {
				break
			}
			m.Managed.Request++
			m.Managed.Root = l.Target
			m.Managed.Phase = ManagedReady
			m.Managed.Error, m.Managed.Message = "", ""
			d := m.Download
			m.Download = DownloadState{Settings: d.Settings, SettingsRequest: d.SettingsRequest, Request: d.Request + 1, OfferRequest: d.OfferRequest + 1, OfficialRunning: d.OfficialRunning, GameRunning: d.GameRunning, GameSince: d.GameSince}
			oldToken := m.VoicePack.Token
			m.VoicePack = InitialVoicePackState()
			m.VoicePack.Root = l.Target
			m.VoicePack.Token = oldToken + 1
			m.Download.operation = downloadOperationRecover
			l.Message = "已切换到新目录，原安装已保留。"
			return m, []Effect{{Kind: EffectRecoverScan, Token: m.Download.Request, Path: l.Target}}
		case LibraryWorld:
			if l.Applying {
				l.Message = "国际服资源已就绪。"
			} else if !l.Stopping && l.Source == m.Managed.Root && m.Overlay == GameSettings {
				l.Confirm = true
			}
		case LibraryScreenshots:
			if e.Path != "" && l.Source == m.Managed.Root && !l.Stopping && m.Overlay == GameSettings {
				return m, []Effect{{Kind: ShowScreenshotFolder, Path: e.Path}}
			}
		case LibraryUsage:
			l.Message = "占用统计完成"
		case LibraryProbe:
			l.Message = "检测完成"
		}
	}
	return m, nil
}
