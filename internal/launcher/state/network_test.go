// SPDX-License-Identifier: GPL-3.0-or-later

package state

import "testing"

func TestNetworkPanelSavesThroughTheShell(t *testing.T) {
	m := InitialNormal()
	m, _ = Reduce(m, Event{Kind: Navigate, Page: LauncherSettings})
	m, _ = Reduce(m, Event{Kind: SelectLauncherSettingsSection, Index: uint8(SettingsNetwork)})
	if m.Page != LauncherSettings || m.Overlay != NoOverlay || m.SettingsSection != SettingsNetwork {
		t.Fatal("panel did not open")
	}
	m, fx := Reduce(m, Event{Kind: NetworkApply, Index: ProxyCustom, Path: "socks5://127.0.0.1:7890", Enabled: true, Message: "https://gh-proxy.com/"})
	n := m.Network
	if !n.Saving || n.Proxy != ProxyCustom || n.ProxyURL != "socks5://127.0.0.1:7890" || !n.Mirror || n.MirrorPrefix != "https://gh-proxy.com/" ||
		len(fx) != 1 || fx[0].Kind != SaveNetwork || fx[0].Token != n.Request {
		t.Fatalf("apply: %+v %+v", n, fx)
	}
	if _, fx := Reduce(m, Event{Kind: NetworkApply}); len(fx) != 0 {
		t.Fatal("second save while saving")
	}
	if stale, _ := Reduce(m, Event{Kind: NetworkSaved, Token: n.Request - 1}); !stale.Network.Saving {
		t.Fatal("stale result applied")
	}
	failed, _ := Reduce(m, Event{Kind: NetworkSaveFailed, Token: n.Request, Message: "代理地址无效"})
	if failed.Network.Saving || failed.Network.Error != "代理地址无效" {
		t.Fatalf("failed: %+v", failed.Network)
	}
	saved, _ := Reduce(m, Event{Kind: NetworkSaved, Token: n.Request})
	if saved.Network.Saving || !saved.Network.Saved || saved.Page != LauncherSettings || saved.Overlay != NoOverlay || saved.SettingsSection != SettingsNetwork {
		t.Fatalf("saved: %+v", saved.Network)
	}
	if bad, fx := Reduce(saved, Event{Kind: NetworkApply, Index: 9}); len(fx) != 0 || bad.Network.Proxy != ProxyCustom {
		t.Fatal("accepted an unknown proxy mode")
	}
}

func TestNetworkMaintenanceShortcut(t *testing.T) {
	m := InitialNormal()
	jump := Event{Kind: SelectLauncherSettingsSection, Index: uint8(SettingsNetwork), ShowMaintenance: true}
	if next, _ := Reduce(m, jump); next.ShowMaintenance {
		t.Fatal("设置未打开")
	}
	m, _ = Reduce(m, Event{Kind: Navigate, Page: LauncherSettings})
	next, fx := Reduce(m, jump)
	if !next.ShowMaintenance || next.Network != m.Network || next.Download != m.Download || len(fx) != 0 {
		t.Fatal("跳转到维护操作不应保存表单")
	}
	next, _ = Reduce(next, Event{Kind: SelectLauncherSettingsSection, Index: uint8(SettingsAbout)})
	if next.ShowMaintenance {
		t.Fatal("离开网络设置后应清除定位状态")
	}
	next, _ = Reduce(next, Event{Kind: Dismiss})
	if next.Page != Home {
		t.Fatal("关于应直接返回主页")
	}
}
