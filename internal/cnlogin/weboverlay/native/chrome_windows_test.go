// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
)

func saveChromePreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	outDir := os.Getenv("ODDWARD_WEB_CHROME_PREVIEW_OUT")
	if outDir == "" {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir preview out: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, name))
	if err != nil {
		t.Fatalf("create preview %s: %v", name, err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode preview %s: %v", name, err)
	}
}

func TestChromeShellTitleBarNavigationAndErrorStates(t *testing.T) {
	var backCalls, fwdCalls, reloadCalls, browserCalls, closeCalls int
	shell := newChromeShell(chromeActions{
		OnBack:    func() { backCalls++ },
		OnForward: func() { fwdCalls++ },
		OnReload:  func() { reloadCalls++ },
		OnBrowser: func() { browserCalls++ },
		OnClose:   func() { closeCalls++ },
	})
	shell.SetState(chromeState{
		Layout: weboverlay.Layout{
			ShowTopBar:      true,
			BackBtn:         true,
			ForwardBtn:      true,
			RefreshBtn:      true,
			BrowserBtn:      true,
			AllowEsc:        true,
			CanTouchOutside: true,
			Title:           "活动公告",
		},
		CardX:        160,
		CardY:        90,
		CardW:        960,
		CardH:        540,
		CanGoBack:    true,
		CanGoForward: false,
		ShowLoading:  true,
		SpinStep:     2,
	})

	tt := ui.NewTester(shell.View, 1280, 720)
	defer tt.SetLocale("")
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveChromePreview(t, tt, "chrome-loading.png")

	if !tt.HasText("活动公告") {
		t.Fatal("title bar missing expected title")
	}
	if !tt.HasText("页面加载中…") {
		t.Fatal("loading panel missing expected caption")
	}
	for _, label := range []string{"后退", "前进", "刷新", "在浏览器中打开", "关闭"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
			t.Fatalf("missing accessible button %q", label)
		}
	}

	if err := tt.Click("后退"); err != nil {
		t.Fatalf("click back: %v", err)
	}
	// Disabled Forward button must not invoke callback.
	_ = tt.Click("前进")
	if err := tt.Click("刷新"); err != nil {
		t.Fatalf("click refresh: %v", err)
	}
	if err := tt.Click("在浏览器中打开"); err != nil {
		t.Fatalf("click browser: %v", err)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click close: %v", err)
	}
	if backCalls != 1 || fwdCalls != 0 || reloadCalls != 1 || browserCalls != 1 || closeCalls != 1 {
		t.Fatalf("unexpected callbacks: back=%d fwd=%d reload=%d browser=%d close=%d", backCalls, fwdCalls, reloadCalls, browserCalls, closeCalls)
	}

	// Switch to official error screen -> shows 加载失败~, 重试 and 关闭页面.
	shell.Update(func(st *chromeState) {
		st.ShowLoading = false
		st.HasError = true
	})
	tt.Frame()
	saveChromePreview(t, tt, "chrome-error.png")

	if !tt.HasText("加载失败~") || !tt.HasText("重试") || !tt.HasText("关闭页面") {
		t.Fatal("error screen missing expected copy")
	}
	tt.SetLocale("en")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Back"); !ok || !tt.HasText("Close page") || !tt.HasText("活动公告") {
		t.Error("活动窗口应翻译控件并保留官方标题")
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	if err := tt.Click("关闭页面"); err != nil {
		t.Fatalf("click error close: %v", err)
	}
	if reloadCalls != 2 || closeCalls != 2 {
		t.Fatalf("error screen callbacks: reload=%d close=%d", reloadCalls, closeCalls)
	}

	// Verify UseHeader hides title text while keeping top bar actions.
	shell.Update(func(st *chromeState) {
		st.HasError = false
		st.Layout.UseHeader = true
		st.PageTitle = "不应显示的标题"
	})
	tt.Frame()
	if tt.HasText("活动公告") || tt.HasText("不应显示的标题") {
		t.Fatal("UseHeader=true should suppress title bar text")
	}
}
