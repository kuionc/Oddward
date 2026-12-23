// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func sampleVoiceSnapshot() VoicePackSnapshot {
	return VoicePackSnapshot{
		Root:             `D:\Games\NTE`,
		CurrentCulture:   "zh",
		SettingsWritable: true,
		Items: [4]VoicePackItem{
			{Language: "zh", Name: "中文", Status: VoiceStatusActive, TotalBytes: 2000, InstalledBytes: 2000, Active: true},
			{Language: "ja", Name: "日语", Status: VoiceStatusNotInstalled, TotalBytes: 1800, DownloadBytes: 1800, MissingFiles: 2},
			{Language: "en", Name: "英语", Status: VoiceStatusInstalled, TotalBytes: 2100, InstalledBytes: 2100},
			{Language: "ko", Name: "韩语", Status: VoiceStatusNeedsUpdate, TotalBytes: 2200, InstalledBytes: 1000, DownloadBytes: 1200, CorruptFiles: 1},
		},
	}
}

func TestVoicePackLoadTokenFencingAndRootReset(t *testing.T) {
	m := Initial()
	m.Managed.Root = `D:\Games\NTE`
	m, fx := Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	if len(fx) != 1 || fx[0].Kind != EffectVoicePackLoad || fx[0].Token == 0 {
		t.Fatalf("expected EffectVoicePackLoad, got %+v", fx)
	}
	tok1 := fx[0].Token

	// 再发一次会提升 token，旧结果必须被丢弃。
	m, fx = Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	tok2 := fx[0].Token
	snap := sampleVoiceSnapshot()
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: tok1, VoicePack: VoicePackPayload{Snapshot: snap}})
	if m.VoicePack.Loaded {
		t.Fatal("stale VoicePackLoaded should be ignored")
	}

	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: tok2, VoicePack: VoicePackPayload{Snapshot: snap}})
	if !m.VoicePack.Loaded || m.VoicePack.CurrentCulture != "zh" || m.VoicePack.Items[0].Status != VoiceStatusActive {
		t.Fatalf("unexpected voice pack state: %+v", m.VoicePack)
	}

	// 切换游戏目录时必须重置旧快照。
	m, fx = Reduce(m, Event{Kind: VoicePackLoad, Path: `E:\Other\NTE`})
	if m.VoicePack.Loaded || m.VoicePack.Root != `E:\Other\NTE` || len(fx) != 1 || fx[0].Kind != EffectVoicePackLoad {
		t.Fatalf("expected root reset, got %+v", m.VoicePack)
	}
}

func TestVoicePackDownloadPauseResumeCancel(t *testing.T) {
	m := Initial()
	m.Managed.Root = `D:\Games\NTE`
	m, fx := Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: fx[0].Token, VoicePack: VoicePackPayload{Snapshot: sampleVoiceSnapshot()}})

	m, fx = Reduce(m, Event{Kind: VoicePackDownloadRequest, VoicePack: VoicePackPayload{Language: "ja", SwitchAfter: true}})
	if len(fx) != 1 || fx[0].Kind != EffectVoicePackDownload || fx[0].VoicePack.Language != "ja" || !fx[0].VoicePack.SwitchAfter {
		t.Fatalf("expected download effect, got %+v", fx)
	}
	tok := fx[0].Token
	if !m.VoicePack.Busy || m.VoicePack.ActiveLang != "ja" || m.VoicePack.Items[1].Status != VoiceStatusDownloading {
		t.Fatalf("unexpected downloading state: %+v", m.VoicePack)
	}

	// 进度更新仅保留真实上报数值。
	m, _ = Reduce(m, Event{Kind: VoicePackProgressEvent, Token: tok, VoicePack: VoicePackPayload{
		Language: "ja", Phase: VoicePhaseDownloading, Downloaded: 500, Total: 1800, Rate: 250, ETASecs: 5,
	}})
	if m.VoicePack.Downloaded != 500 || m.VoicePack.Total != 1800 || m.VoicePack.Rate != 250 || m.VoicePack.ETASecs != 5 {
		t.Fatalf("unexpected progress: %+v", m.VoicePack)
	}

	// 暂停。
	m, fx = Reduce(m, Event{Kind: VoicePackPause})
	if len(fx) != 1 || fx[0].Kind != EffectVoicePackPause || m.VoicePack.Phase != VoicePhasePaused {
		t.Fatalf("expected pause effect and phase, got %+v / %+v", fx, m.VoicePack)
	}
	if m.VoicePack.Busy {
		t.Fatal("paused state should not remain busy")
	}

	// 取消。
	m, fx = Reduce(m, Event{Kind: VoicePackCancel})
	if len(fx) != 1 || fx[0].Kind != EffectVoicePackCancel || m.VoicePack.ActiveLang != "" {
		t.Fatalf("expected cancel effect, got %+v / %+v", fx, m.VoicePack)
	}
}

func TestVoicePackGuardsAndPresentation(t *testing.T) {
	m := Initial()
	m.Managed.Root = `D:\Games\NTE`
	snap := sampleVoiceSnapshot()
	snap.GameRunning = true
	m, fx := Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: fx[0].Token, VoicePack: VoicePackPayload{Snapshot: snap}})

	// 游戏运行中拒绝切换和提交。
	m, fx = Reduce(m, Event{Kind: VoicePackSwitchRequest, VoicePack: VoicePackPayload{Language: "en"}})
	if len(fx) != 0 {
		t.Fatalf("switch should be blocked while game running, got %+v", fx)
	}
	p := PresentVoicePack(m)
	if p.CanMutate || p.BlockedReason == "" {
		t.Fatalf("expected blocked presentation, got %+v", p)
	}
	if p.Items[2].CanSwitch {
		t.Fatal("switch button must be disabled while game running")
	}

	// 游戏退出但删除标记阻断韩语。
	snap.GameRunning = false
	snap.Items[3].BlockedByDeleteList = true
	m, fx = Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: fx[0].Token, VoicePack: VoicePackPayload{Snapshot: snap}})
	m, fx = Reduce(m, Event{Kind: VoicePackDownloadRequest, VoicePack: VoicePackPayload{Language: "ko"}})
	if len(fx) != 0 {
		t.Fatalf("delete-list-blocked language should reject download, got %+v", fx)
	}
	p = PresentVoicePack(m)
	if p.Items[3].CanDownload || p.Items[3].CanSwitch {
		t.Fatalf("delete-list-blocked item should disallow actions: %+v", p.Items[3])
	}
	if !p.Items[2].CanSwitch {
		t.Fatalf("unrelated installed language should remain switchable: %+v", p.Items[2])
	}

	// 目录解析失败时全部标为不可用。
	snap.CatalogError = "语音资源目录格式异常或无法解密"
	m, fx = Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: fx[0].Token, VoicePack: VoicePackPayload{Snapshot: snap}})
	p = PresentVoicePack(m)
	for i, item := range p.Items {
		if item.CanDownload || item.CanSwitch {
			t.Fatalf("item %d should be disabled on catalog error: %+v", i, item)
		}
	}

	// 设置文件不可写时允许下载文件，但禁止切换与「下载并切换」。
	snap.CatalogError = ""
	snap.SettingsWritable = false
	snap.SettingsError = "游戏设置文件格式异常或无法解密"
	m, fx = Reduce(m, Event{Kind: VoicePackLoad, Path: m.Managed.Root})
	m, _ = Reduce(m, Event{Kind: VoicePackLoaded, Token: fx[0].Token, VoicePack: VoicePackPayload{Snapshot: snap}})
	p = PresentVoicePack(m)
	if p.Items[2].CanSwitch || p.Items[1].CanDownloadAndSwitch || !p.Items[1].CanDownload {
		t.Fatalf("unexpected writability presentation: ja=%+v en=%+v", p.Items[1], p.Items[2])
	}
	m, fx = Reduce(m, Event{Kind: VoicePackSwitchRequest, VoicePack: VoicePackPayload{Language: "en"}})
	if len(fx) != 0 {
		t.Fatalf("switch should be refused when settings unreadable, got %+v", fx)
	}
}

func TestVoicePackDetailsVisibility(t *testing.T) {
	m := Initial()
	m.Managed.Root = sampleVoiceSnapshot().Root
	toggle := Event{Kind: VoicePackToggleDetails}
	if next, fx := Reduce(m, toggle); next != m || len(fx) != 0 {
		t.Fatal("游戏管理以外不能展开语音包")
	}
	m.Overlay = GameSettings
	open, fx := Reduce(m, toggle)
	if !open.VoicePack.DetailsOpen || len(fx) != 0 {
		t.Fatal("展开列表不应触发下载或刷新")
	}
	if next, fx := Reduce(open, toggle); next != m || len(fx) != 0 {
		t.Fatal("收起列表应恢复原状态")
	}
	if next, fx := Reduce(open, Event{Kind: Dismiss}); next != m || len(fx) != 0 {
		t.Fatal("返回上一级时应保留游戏设置")
	}
	open.VoicePack.Busy = true
	if next, fx := Reduce(open, toggle); next != open || len(fx) != 0 {
		t.Fatal("任务执行时不能隐藏语音包操作")
	}
}
