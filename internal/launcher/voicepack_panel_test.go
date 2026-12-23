// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

type fakeVoicePackBackend struct {
	mu          sync.Mutex
	snap        state.VoicePackSnapshot
	loadCalls   int
	switchCalls []string
	dlCalls     []string
}

func newFakeVoicePackBackend(root string) *fakeVoicePackBackend {
	return &fakeVoicePackBackend{
		snap: state.VoicePackSnapshot{
			Root:             root,
			CurrentCulture:   "zh",
			SettingsWritable: true,
			Items: [4]state.VoicePackItem{
				{Language: "zh", Name: "中文", Status: state.VoiceStatusActive, TotalBytes: 2231096663, InstalledBytes: 2231096663, Active: true},
				{Language: "ja", Name: "日语", Status: state.VoiceStatusNotInstalled, TotalBytes: 2113394027, DownloadBytes: 2113394027, MissingFiles: 56},
				{Language: "en", Name: "英语", Status: state.VoiceStatusInstalled, TotalBytes: 2292116751, InstalledBytes: 2292116751},
				{Language: "ko", Name: "韩语", Status: state.VoiceStatusNeedsUpdate, TotalBytes: 2509297477, InstalledBytes: 1200000000, DownloadBytes: 1309297477, CorruptFiles: 2},
			},
		},
	}
}

func (f *fakeVoicePackBackend) Load(_ context.Context, _ string) (state.VoicePackSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadCalls++
	return f.snap, nil
}

func (f *fakeVoicePackBackend) Download(_ context.Context, _ string, lang string, switchAfter bool, report func(VoicePackProgress)) (state.VoicePackSnapshot, error) {
	f.mu.Lock()
	f.dlCalls = append(f.dlCalls, lang)
	f.mu.Unlock()
	if report != nil {
		report(VoicePackProgress{Language: lang, Phase: state.VoicePhaseDownloading, Downloaded: 500 << 20, Total: 2000 << 20, Rate: 25 << 20, ETASecs: 60})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.snap.Items {
		if f.snap.Items[i].Language == lang {
			f.snap.Items[i].InstalledBytes = f.snap.Items[i].TotalBytes
			f.snap.Items[i].DownloadBytes = 0
			f.snap.Items[i].MissingFiles = 0
			f.snap.Items[i].CorruptFiles = 0
			f.snap.Items[i].Status = state.VoiceStatusInstalled
			if switchAfter {
				f.snap.CurrentCulture = lang
			}
		}
	}
	if switchAfter {
		for i := range f.snap.Items {
			isActive := f.snap.Items[i].Language == lang
			f.snap.Items[i].Active = isActive
			if isActive {
				f.snap.Items[i].Status = state.VoiceStatusActive
			} else if f.snap.Items[i].Status == state.VoiceStatusActive {
				f.snap.Items[i].Status = state.VoiceStatusInstalled
			}
		}
	}
	return f.snap, nil
}

func (f *fakeVoicePackBackend) Switch(_ context.Context, _ string, lang string) (state.VoicePackSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.switchCalls = append(f.switchCalls, lang)
	f.snap.CurrentCulture = lang
	for i := range f.snap.Items {
		isActive := f.snap.Items[i].Language == lang
		f.snap.Items[i].Active = isActive
		if isActive {
			f.snap.Items[i].Status = state.VoiceStatusActive
		} else if f.snap.Items[i].Status == state.VoiceStatusActive {
			f.snap.Items[i].Status = state.VoiceStatusInstalled
		}
	}
	return f.snap, nil
}

func TestVoicePackPanelLoadsAndSwitchesAndLabels(t *testing.T) {
	root := `D:\Games\NTE`
	s := NewShell(normalFixture(state.ManagedReady))
	defer s.Dispose()
	s.Model.Managed.Root = root
	s.Model.ReducedMotion = true
	s.Model.Overlay = state.GameSettings
	s.Model.Download.Branch = state.GameEditionFHD
	s.Model.Download.Current = "1.6.8"
	fb := newFakeVoicePackBackend(root)
	s.VoicePackBackend = fb

	tt := ui.NewTester(s.View, 1280, 720)
	// 首帧触发 VoicePackLoad，等待后台 goroutine 投递结果。
	tt.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if s.Model.VoicePack.Loaded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !s.Model.VoicePack.Loaded {
		t.Fatal("voice pack snapshot did not load in time")
	}

	if clickFailed(tt, "管理语音包") {
		t.Fatal("语音包管理不可达")
	}
	tt.Frame()
	for _, label := range []string{
		"语音包管理",
		"刷新语音包状态",
		"切换到英语语音",
		"下载日语语音包",
		"下载并切换到日语语音",
	} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing accessible label %q", label)
		}
	}

	defer tt.SetLocale("")
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Missing: 0 · Update or repair: 2") {
		t.Error("语音包数量未随界面语言刷新")
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	// 滚动到语音包区域以确保按钮在可视区域并点击切换。
	tt.Scroll(ui.Point{X: 640, Y: 420}, 0, 260)
	tt.Frame()
	if err := tt.Click("切换到英语语音"); err != nil {
		t.Fatalf("could not click switch to English: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if s.Model.VoicePack.CurrentCulture == "en" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s.Model.VoicePack.CurrentCulture != "en" {
		t.Fatalf("expected current culture en after switch, got %q", s.Model.VoicePack.CurrentCulture)
	}
}

func TestVoicePackPanelGameRunningDisablesActionsAndHighContrast(t *testing.T) {
	root := `D:\Games\NTE`
	s := NewShell(normalFixture(state.ManagedReady))
	defer s.Dispose()
	s.Model.Managed.Root = root
	s.Model.ReducedMotion = true
	s.Model.Overlay = state.GameSettings
	s.Model.Download.Branch = state.GameEditionFHD
	s.Model.Download.Current = "1.6.8"
	fb := newFakeVoicePackBackend(root)
	fb.snap.GameRunning = true
	s.VoicePackBackend = fb

	tt := ui.NewTester(s.View, 1280, 720)
	tt.SetPreferences(ui.Preferences{HighContrast: true, ReduceTransparency: true, ReduceMotion: true})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if s.Model.VoicePack.Loaded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !s.Model.VoicePack.Loaded {
		t.Fatal("voice pack snapshot did not load")
	}
	if clickFailed(tt, "管理语音包") {
		t.Fatal("语音管理不可达")
	}
	if _, ok := tt.Find("游戏正在运行，请先退出游戏后再提交或切换语音包。"); !ok {
		t.Fatal("expected running-game blocking banner")
	}
	if _, ok := tt.Find("切换到英语语音"); ok {
		t.Fatal("switch action should be hidden/disabled while game running")
	}
	if _, ok := tt.Find("下载日语语音包"); ok {
		t.Fatal("download action should be hidden/disabled while game running")
	}
}

func TestRenderVoicePackPreviewFrames(t *testing.T) {
	out := os.Getenv("ODDWARD_VOICEPACK_OUT")
	if out == "" {
		t.Skip("set ODDWARD_VOICEPACK_OUT to render voice pack preview frames")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	saveFrame := func(name string, prefs ui.Preferences, configure func(*Shell, *fakeVoicePackBackend)) {
		t.Helper()
		root := `D:\Games\NTE`
		s := NewShell(normalFixture(state.ManagedReady))
		defer s.Dispose()
		s.Model.Managed.Root = root
		s.Model.ReducedMotion = true
		s.Model.Overlay = state.GameSettings
		s.Model.Download.Branch = state.GameEditionFHD
		s.Model.Download.Current = "1.6.8"
		fb := newFakeVoicePackBackend(root)
		configure(s, fb)
		s.VoicePackBackend = fb

		tt := ui.NewTester(s.View, 1280, 720)
		tt.SetPreferences(prefs)
		tt.Frame()
		tt.Scroll(ui.Point{X: 640, Y: 420}, 0, 520)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		img := tt.Image()
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	saveFrame("01-voicepack-ready", ui.Preferences{ReduceMotion: true}, func(s *Shell, fb *fakeVoicePackBackend) {
		s.Model.VoicePack = state.InitialVoicePackState()
		s.Model.VoicePack.Root = fb.snap.Root
		s.Model.VoicePack.Loaded = true
		s.Model.VoicePack.CurrentCulture = fb.snap.CurrentCulture
		s.Model.VoicePack.SettingsWritable = true
		s.Model.VoicePack.Items = fb.snap.Items
	})
	saveFrame("02-voicepack-downloading", ui.Preferences{ReduceMotion: true}, func(s *Shell, fb *fakeVoicePackBackend) {
		s.Model.VoicePack = state.InitialVoicePackState()
		s.Model.VoicePack.Root = fb.snap.Root
		s.Model.VoicePack.Loaded = true
		s.Model.VoicePack.Busy = true
		s.Model.VoicePack.Action = state.VoiceActionDownload
		s.Model.VoicePack.ActiveLang = "ja"
		s.Model.VoicePack.Phase = state.VoicePhaseDownloading
		s.Model.VoicePack.Downloaded = 842 << 20
		s.Model.VoicePack.Total = 2015 << 20
		s.Model.VoicePack.Rate = 24 << 20
		s.Model.VoicePack.ETASecs = 48
		s.Model.VoicePack.CurrentCulture = "zh"
		s.Model.VoicePack.SettingsWritable = true
		s.Model.VoicePack.Items = fb.snap.Items
		s.Model.VoicePack.Items[1].Status = state.VoiceStatusDownloading
	})
	saveFrame("03-voicepack-blocked-hc", ui.Preferences{HighContrast: true, ReduceTransparency: true, ReduceMotion: true}, func(s *Shell, fb *fakeVoicePackBackend) {
		s.Model.VoicePack = state.InitialVoicePackState()
		s.Model.VoicePack.Root = fb.snap.Root
		s.Model.VoicePack.Loaded = true
		s.Model.VoicePack.GameRunning = true
		s.Model.VoicePack.CurrentCulture = "zh"
		s.Model.VoicePack.SettingsWritable = true
		s.Model.VoicePack.Items = fb.snap.Items
		s.Model.VoicePack.Items[3].BlockedByDeleteList = true
	})
}
