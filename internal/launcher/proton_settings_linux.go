// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package launcher

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/launcher/state"
)

func (s *Shell) platformSettingsExtraSection(section state.LauncherSettingsSection) bool {
	if section != state.SettingsProton {
		return false
	}
	s.protonSettingsSection()
	return true
}

func (s *Shell) protonSettingsSection() {
	sig := s.ensureSignals()
	formErr := ui.NewSignal(s.ProtonForm.Error)

	fieldInput := func(key, label, placeholder string, value *ui.Signal[string], dst *string, disabled func() bool, height float32) {
		if height <= 0 {
			height = 38
		}
		s.textField(value).Placeholder(placeholder).Key(key).Label(label).
			Style(style.Width(style.Fill), style.MinWidth(0), style.Height(height), style.Padding(7, 12), style.Radius(10),
				style.BorderWidth(1), style.BorderColor(hairline), style.Background(bezel), style.Font(monoFont),
				style.TextColor(paper), style.FontSize(13)).
			Disabled(disabled).
			OnChange(func() { *dst = value.Peek() })
	}
	fieldDisabled := func() bool {
		_ = sig.settings.Get()
		return s.Model.Proton.Saving
	}
	pathRow := func(key, label, placeholder string, value *ui.Signal[string], dst *string, actionLabel, actionKey string, action func(context.Context) (string, error)) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Text(label).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				fieldInput(key, label, placeholder, value, dst, fieldDisabled, 38)
				if action != nil {
					s.quietButton(actionKey, Localize(actionLabel), false).Style(style.Height(38), style.Radius(stationButtonRadius), style.Padding(0, 12)).OnClick(func() {
						path, err := action(s.ctx)
						if err != nil || path == "" {
							return
						}
						*dst = path
						value.Set(path)
					})
				}
			})
		})
	}
	switchRow := func(key, title, desc string, value *ui.Signal[bool], dst *bool, disabled func() bool) {
		var caption ui.Element
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				caption = ui.Text(Localize(title)).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(paper))
				if desc != "" {
					ui.Text(Localize(desc)).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
				}
			})
			s.formSwitch(key, caption, value, disabled, func(on bool) { *dst = on })
		})
	}
	choiceRow := func(key, label string, options []struct{ value, label string }, current *ui.Signal[string], dst *string, disabled func() bool) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Text(Localize(label)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
			ui.DynamicOn(current.Get, func(selected string) {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
					for _, option := range options {
						opt := option
						b := s.quietButton(key+"-"+opt.value, Localize(opt.label), disabled()).Style(style.Height(34), style.Radius(10), style.Padding(0, 12))
						if selected == opt.value {
							b.Style(style.TextColor(s.toneText()), style.BorderColor(s.toneText()))
						}
						b.OnClick(func() {
							*dst = opt.value
							current.Set(opt.value)
						})
					}
				})
			})
		})
	}
	setForm := func(settings state.ProtonSettings) {
		s.ProtonForm = protonFormFromSettings(settings)
		s.syncFormSignals()
		formErr.Set("")
	}

	settingsSectionHeader(Localize("Proton 启动"), Localize("Linux 专属的 Proton 运行环境、包装器与兼容性设置"))

	ui.Dynamic(func() {
		_ = sig.settings.Get()
		p := s.Model.Proton
		s.settingsGroupCard("proton-runtime-card", func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				ui.Text(Localize("运行环境")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
				ui.Text(Localize("只使用本机已有 Proton，不下载或安装 Proton；留空时自动检测。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
			})
			hairlineRule()
			pathRow("proton-path", Localize("Proton 可执行文件"), Localize("留空自动检测，例如 ~/.local/share/Steam/.../proton"), sig.protonPath, &s.ProtonForm.ProtonPath, "选择文件", "proton-pick-file", s.PickProtonExecutable)
			ui.Dynamic(func() {
				_ = sig.settings.Get()
				p := s.Model.Proton
				if p.CandidateCount == 0 {
					ui.Text(Localize("未自动发现现有 Proton；可手动选择 proton 可执行文件。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
					return
				}
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text(Localize("已发现 Proton 版本：")+p.Candidates[0]).Style(style.Font(monoFont), style.FontSize(11.5), style.TextColor(muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(p.Candidates[0])
					s.quietButton("proton-candidates", Localize("选择已发现版本"), p.Saving).Style(style.Height(32), style.Radius(10), style.Padding(0, 12)).Menu(func(m *ui.Menu) {
						for i := 0; i < int(p.CandidateCount); i++ {
							path := p.Candidates[i]
							m.Item(path).OnClick(func() {
								s.ProtonForm.ProtonPath = path
								s.rx.sig.protonPath.Set(path)
							})
						}
					})
				})
			})
			pathRow("proton-prefix", Localize("Proton 前缀目录（STEAM_COMPAT_DATA_PATH）"), Localize("留空自动推断或使用默认前缀"), sig.protonPrefix, &s.ProtonForm.PrefixPath, "选择目录", "proton-pick-prefix", s.PickProtonPrefix)
			fieldInput("proton-windows-root", Localize("游戏 Windows 路径"), `留空自动推导，例如 C:\Neverness To Everness`, sig.protonWindowsRoot, &s.ProtonForm.WindowsRoot, fieldDisabled, 38)
			pathRow("proton-helper", Localize("Helper 路径（cnhelper.exe）"), Localize("留空使用启动器同目录的 cnhelper.exe"), sig.protonHelper, &s.ProtonForm.HelperPath, "选择文件", "proton-pick-helper", s.PickProtonHelper)
			hairlineRule()
			ui.Text(Localize("本机能力检测")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
			s.protonCapabilitiesRow(s.Model.Proton.Capabilities)
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Box().Style(style.Grow(1))
				s.quietButton("proton-redetect", Localize("重新检测"), p.Detecting).Style(style.Height(34), style.Radius(10), style.Padding(0, 14)).OnClick(func() {
					s.Dispatch(state.Event{Kind: state.ProtonSettingsDetect})
				})
			})
			ui.Dynamic(func() {
				_ = sig.settings.Get()
				p := s.Model.Proton
				if p.Detecting {
					ui.Text(Localize("正在检测 Proton 与本机组件…")).Style(style.FontSize(12), style.TextColor(muted))
				} else if p.DetectError != "" {
					ui.Text(localizedFeedback(p.DetectError)).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.5))
				}
			})
		})
	})

	ui.Dynamic(func() {
		_ = sig.settings.Get()
		p := s.Model.Proton
		caps := p.Capabilities
		s.settingsGroupCard("proton-launch-card", func() {
			ui.Text(Localize("启动包装器")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
			hairlineRule()
			switchRow("proton-wayland", "Wayland", "设置 PROTON_ENABLE_WAYLAND=1。", sig.protonWayland, &s.ProtonForm.UseWayland, fieldDisabled)
			if !caps.HasWaylandSession {
				ui.Text(Localize("当前桌面会话未检测到 Wayland；如游戏无法启动可关闭此选项。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			hairlineRule()
			switchRow("proton-sdl", "SDL 控制器输入", "设置 PROTON_PREFER_SDL=1，让非 Steam 启动的手柄以 XInput 形式工作。", sig.protonSDL, &s.ProtonForm.UseSDLInput, fieldDisabled)
			hairlineRule()
			switchRow("proton-gamescope", "Gamescope", "将游戏放入 gamescope 合成器中运行。", sig.protonGamescope, &s.ProtonForm.UseGamescope, func() bool {
				_ = sig.settings.Get()
				return p.Saving || (!caps.HasGamescope && !s.ProtonForm.UseGamescope)
			})
			if !caps.HasGamescope {
				ui.Text(Localize("未检测到 gamescope，安装后才能启用。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			ui.DynamicOn(sig.protonGamescope.Get, func(enabled bool) {
				if !enabled {
					return
				}
				ui.Column().Style(style.Width(style.Fill), style.Gap(12), style.Padding(2, 0, 2, 2)).Children(func() {
					choiceRow("proton-gamescope-mode", "Gamescope 显示模式", []struct{ value, label string }{
						{"fullscreen", "全屏"}, {"borderless", "无边框"}, {"windowed", "窗口"},
					}, sig.protonGamescopeMode, &s.ProtonForm.GamescopeMode, fieldDisabled)
					choiceRow("proton-gamescope-upscaler", "缩放器", []struct{ value, label string }{
						{"auto", "自动"}, {"fsr", "AMD FSR"}, {"nis", "NVIDIA NIS"}, {"integer", "Integer"}, {"stretch", "Stretch"},
					}, sig.protonGamescopeUpscaler, &s.ProtonForm.GamescopeUpscaler, fieldDisabled)
					ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Wrap(true)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(170), style.Gap(6)).Children(func() {
							ui.Text(Localize("渲染分辨率（WIDTHxHEIGHT）")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
							fieldInput("proton-render-res", Localize("渲染分辨率（WIDTHxHEIGHT）"), "1280x720", sig.protonRenderRes, &s.ProtonForm.GamescopeRenderRes, fieldDisabled, 36)
						})
						ui.Column().Style(style.Grow(1), style.MinWidth(170), style.Gap(6)).Children(func() {
							ui.Text(Localize("输出分辨率（WIDTHxHEIGHT）")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
							fieldInput("proton-output-res", Localize("输出分辨率（WIDTHxHEIGHT）"), "1920x1080", sig.protonOutputRes, &s.ProtonForm.GamescopeOutputRes, fieldDisabled, 36)
						})
						ui.Column().Style(style.Width(120), style.Gap(6)).Children(func() {
							ui.Text(Localize("FPS 上限（0 关闭）")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
							fieldInput("proton-fps", Localize("FPS 上限（0 关闭）"), "0", sig.protonFPSLimit, &s.ProtonForm.GamescopeFPSLimit, fieldDisabled, 36)
						})
					})
					switchRow("proton-hdr", "HDR", "启用 gamescope --hdr-enabled。", sig.protonHDR, &s.ProtonForm.GamescopeHDR, fieldDisabled)
					ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
						ui.Text(Localize("Gamescope 额外参数")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
						fieldInput("proton-gamescope-extra", Localize("Gamescope 额外参数"), "--rt --immediate", sig.protonExtraArgs, &s.ProtonForm.GamescopeExtraArgs, fieldDisabled, 36)
					})
				})
			})
			hairlineRule()
			switchRow("proton-gamemode", "GameMode", "在 Proton 前运行 gamemoderun 或自定义命令。", sig.protonGameMode, &s.ProtonForm.UseGameMode, fieldDisabled)
			ui.DynamicOn(sig.protonGameMode.Get, func(enabled bool) {
				if !enabled {
					return
				}
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Text(Localize("GameMode 命令")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(paper))
					fieldInput("proton-gamemode-command", Localize("GameMode 命令"), "gamemoderun", sig.protonGameModeCommand, &s.ProtonForm.GameModeCommand, fieldDisabled, 36)
				})
			})
			if !caps.HasGameMode {
				ui.Text(Localize("未检测到 gamemoderun；如填写自定义命令可继续使用。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			hairlineRule()
			switchRow("proton-mangohud", "MangoHud", "显示性能叠加层；启用 Gamescope 时使用 --mangoapp。", sig.protonMango, &s.ProtonForm.UseMangoHud, func() bool {
				_ = sig.settings.Get()
				return p.Saving || (!caps.HasMangoHud && !s.ProtonForm.UseMangoHud)
			})
			if !caps.HasMangoHud {
				ui.Text(Localize("未检测到 mangohud，安装后才能启用。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
		})
	})

	ui.Dynamic(func() {
		_ = sig.settings.Get()
		p := s.Model.Proton
		caps := p.Capabilities
		dlssDisabled := func(field bool) func() bool {
			return func() bool {
				_ = sig.settings.Get()
				return p.Saving || (!caps.HasNVIDIA && !field)
			}
		}
		s.settingsGroupCard("proton-performance-card", func() {
			ui.Text(Localize("性能与兼容性")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
			hairlineRule()
			switchRow("proton-dxvk-async", "DXVK Async", "设置 DXVK_ASYNC=1（可能增加部分游戏的崩溃概率）。", sig.protonDXVKAsync, &s.ProtonForm.UseDXVKAsync, fieldDisabled)
			hairlineRule()
			switchRow("proton-fsync", "启用 FSYNC", "关闭时设置 PROTON_NO_FSYNC=1。", sig.protonFSync, &s.ProtonForm.UseFSync, fieldDisabled)
			hairlineRule()
			switchRow("proton-esync", "启用 ESYNC", "关闭时设置 PROTON_NO_ESYNC=1。", sig.protonESync, &s.ProtonForm.UseESync, fieldDisabled)
			hairlineRule()
			switchRow("proton-prime", "PRIME 独显渲染", "将渲染负载交给独立显卡。", sig.protonPrime, &s.ProtonForm.UsePrimeOffload, fieldDisabled)
			if caps.HybridGraphics && !s.ProtonForm.UsePrimeOffload {
				ui.Text(Localize("检测到混合显卡，建议在集显设备上开启 PRIME 独显渲染。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			hairlineRule()
			switchRow("proton-dlss-upgrade", "DLSS 升级", "设置 PROTON_DLSS_UPGRADE=1，仅 NVIDIA 驱动有效。", sig.protonDLSSUpgrade, &s.ProtonForm.DLSSUpgrade, dlssDisabled(s.ProtonForm.DLSSUpgrade))
			hairlineRule()
			switchRow("proton-dlss-indicator", "DLSS 指示器", "设置 PROTON_DLSS_INDICATOR=1，仅 NVIDIA 驱动有效。", sig.protonDLSS, &s.ProtonForm.DLSSIndicator, dlssDisabled(s.ProtonForm.DLSSIndicator))
			hairlineRule()
			switchRow("proton-reflex", "Vulkan Reflex", "设置 DXVK_NVAPI_VKREFLEX=1，仅 NVIDIA 驱动有效。", sig.protonReflex, &s.ProtonForm.UseVKReflex, dlssDisabled(s.ProtonForm.UseVKReflex))
			if !caps.HasNVIDIA {
				ui.Text(Localize("未检测到 NVIDIA 驱动，DLSS 与 Vulkan Reflex 选项已禁用。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			hairlineRule()
			switchRow("proton-canonical-hole", "Canonical Hole", "设置 WINE_CANONICAL_HOLE=skip_volatile_check。", sig.protonCanonical, &s.ProtonForm.UseCanonicalHole, fieldDisabled)
			if caps.HasNTSync {
				ui.Text(Localize("已检测到 /dev/ntsync，启动时将自动设置 PROTON_ENABLE_NTSYNC=1。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
		})
	})

	ui.Dynamic(func() {
		_ = sig.settings.Get()
		p := s.Model.Proton
		s.settingsGroupCard("proton-env-card", func() {
			ui.Text(Localize("自定义环境变量")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
			ui.Text(Localize("每行一个 KEY=VALUE，以 # 开头为注释；不要填写密码、令牌等秘密。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
			ui.TextArea(sig.protonEnvVars).Placeholder("KEY=VALUE").Lines(3, 8).Key("proton-env-vars").Label(Localize("自定义环境变量")).
				Style(style.Width(style.Fill), style.MinHeight(96), style.Padding(8, 12), style.Radius(10), style.BorderWidth(1), style.BorderColor(hairline), style.Background(bezel), style.Font(monoFont), style.TextColor(paper), style.FontSize(13)).
				Disabled(fieldDisabled).
				OnChange(func() { s.ProtonForm.CustomEnvVars = sig.protonEnvVars.Peek() })
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Padding(2, 0, 0, 0)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Dynamic(func() {
						_ = sig.settings.Get()
						message := formErr.Get()
						if message == "" {
							message = p.Error
						}
						if message != "" {
							ui.Text(localizedFeedback(message)).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.5))
						} else if p.Saved {
							ui.Text(Localize("Proton 设置已保存，下次启动游戏生效")).Style(style.FontSize(12), style.TextColor(s.toneText()))
						}
					})
				})
				s.quietButton("proton-defaults", Localize("恢复默认"), p.Saving).Style(style.Height(36), style.Radius(stationButtonRadius), style.Padding(0, 14)).OnClick(func() {
					setForm(state.DefaultProtonSettings())
				})
				label := Localize("保存")
				if p.Saving {
					label = Localize("正在保存…")
				}
				s.accentButton("proton-save", label).Style(style.Height(36), style.Radius(stationButtonRadius), style.Padding(0, 24)).Disabled(p.Saving).OnClick(func() {
					settings, err := s.ProtonForm.settings()
					if err != nil {
						s.ProtonForm.Error = err.Error()
						formErr.Set(err.Error())
						return
					}
					s.ProtonForm.Error = ""
					formErr.Set("")
					s.Dispatch(state.Event{Kind: state.ProtonSettingsApply, ProtonSettings: settings})
				})
			})
		})
	})
	s.accountBackendSection(sig)
}

func accountBackendOptionLabel(backend string) string {
	switch backend {
	case "secret-service":
		return Localize("Secret Service")
	case "bitwarden":
		return Localize("Bitwarden")
	case "memory":
		return Localize("内存会话（不持久化）")
	default:
		return Localize("自动（优先 Secret Service，其次 Bitwarden）")
	}
}

func accountStorageKindLabel(kind string) string {
	switch kind {
	case "secret-service":
		return Localize("Secret Service")
	case "bitwarden":
		return Localize("Bitwarden")
	case "memory":
		return Localize("内存会话（不持久化）")
	case "dpapi":
		return "DPAPI"
	default:
		return kind
	}
}

func accountKeyLocation(kind string) string {
	switch kind {
	case "secret-service":
		return Localize("系统密钥环（Secret Service）")
	case "bitwarden":
		return Localize("Bitwarden 安全笔记：") + "Oddward Accounts Master Key"
	case "memory":
		return Localize("未保存（内存会话）")
	default:
		return "—"
	}
}

func (s *Shell) accountBackendSection(sig *shellSignals) {
	ui.Dynamic(func() {
		_ = sig.settings.Get()
		a := s.Model.Proton.Account
		s.settingsGroupCard("linux-account-backend-card", func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				ui.Text(Localize("Linux 账号存储（主密钥后端）")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(paper))
				ui.Text(Localize("选择 Oddward 主密钥保存在 Secret Service 还是 Bitwarden；只保存后端名称，不保存密钥，修改后下次启动生效。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.5))
			})
			hairlineRule()
			ui.Text(Localize("下次启动生效：")+accountBackendOptionLabel(a.Status.Effective)).Style(style.FontSize(13), style.TextColor(paper))
			if a.Status.Override != "" {
				ui.Text(Localize("已被")+a.Status.Override+Localize("覆盖，设置页保存的选择下次不带覆盖参数时生效。")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			}
			active := a.Status.ActiveStorageKind
			ui.Text(Localize("当前会话存储：")+accountStorageKindLabel(active)).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			if active == "memory" {
				ui.Text(Localize("当前为内存会话：账号不会持久化，塔吉多关联与抽卡同步不可用。")).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.45))
			}
			ui.Text(Localize("主密钥位置：")+accountKeyLocation(active)).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			if s.LocalDataDir != "" {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(Localize("加密账号数据：")+filepath.Join(s.LocalDataDir, "oddward.db")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
						ui.Text(Localize("账号镜像目录：")+filepath.Join(s.LocalDataDir, "accounts")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
					})
					s.quietButton("account-storage-open-folder", Localize("打开文件夹"), s.OpenFolder == nil).
						Style(style.Height(32), style.Radius(16), style.Padding(0, 12)).
						OnClick(func() {
							if s.OpenFolder != nil {
								s.OpenFolder(s.LocalDataDir)
							}
						})
				})
			}
			if s.Model.HomeAccounts.Count > 0 {
				ui.Text(Localize("已保存账号加密方式：")).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
				mismatch := false
				for i := 0; i < int(s.Model.HomeAccounts.Count); i++ {
					account := s.Model.HomeAccounts.Accounts[i]
					label := account.Label
					if s.Model.Station.Privacy || label == "" {
						label = fmt.Sprintf(Localize("账号 %d"), i+1)
					}
					backendLabel := accountStorageKindLabel(account.Protection)
					if backendLabel == "" {
						backendLabel = "—"
					}
					other := account.Protection != "" && active != "" && active != "memory" && account.Protection != active
					color := muted
					if other {
						mismatch = true
						color = warning
					}
					ui.Text(label+" — "+backendLabel).Style(style.FontSize(12), style.TextColor(color), style.LineHeight(1.45))
				}
				if mismatch {
					ui.Text(Localize("有已保存账号由其他后端加密，当前无法读取。")).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.45))
				}
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
				for _, option := range []string{"auto", "secret-service", "bitwarden"} {
					value := option
					selected := a.Status.Stored == value || (a.Status.Stored == "" && value == "auto")
					b := s.quietButton("account-backend-"+value, accountBackendOptionLabel(value), a.Saving).Style(style.Height(34), style.Radius(10), style.Padding(0, 12))
					if selected {
						b.Style(style.TextColor(s.toneText()), style.BorderColor(s.toneText()))
					}
					b.OnClick(func() {
						s.Dispatch(state.Event{Kind: state.AccountBackendApply, AccountBackend: value})
					})
				}
			})
			secretStatus := Localize("可用")
			if !a.Status.SecretServiceAvailable {
				secretStatus = Localize("不可用：") + a.Status.SecretServiceError
			}
			ui.Text(Localize("Secret Service：")+secretStatus).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			bitwardenStatus := Localize("可用")
			if a.Status.BitwardenAvailable {
				if a.Status.BitwardenSummary != "" {
					bitwardenStatus = Localize("可用（") + a.Status.BitwardenSummary + Localize("）")
				}
			} else {
				bitwardenStatus = Localize("不可用：") + a.Status.BitwardenError
			}
			ui.Text(Localize("Bitwarden：")+bitwardenStatus).Style(style.FontSize(12), style.TextColor(muted), style.LineHeight(1.45))
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					switch {
					case a.Error != "":
						ui.Text(localizedFeedback(a.Error)).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.5))
					case a.DetectError != "":
						ui.Text(Localize("检测失败：")+localizedFeedback(a.DetectError)).Style(style.FontSize(12), style.TextColor(warning), style.LineHeight(1.5))
					case a.Detecting:
						ui.Text(Localize("正在检测账号后端…")).Style(style.FontSize(12), style.TextColor(muted))
					case a.Saved:
						ui.Text(Localize("账号存储后端已保存，下次启动生效")).Style(style.FontSize(12), style.TextColor(s.toneText()))
					}
				})
				s.quietButton("account-backend-detect", Localize("重新检测后端"), a.Detecting || a.Saving).Style(style.Height(34), style.Radius(stationButtonRadius), style.Padding(0, 12)).OnClick(func() {
					s.Dispatch(state.Event{Kind: state.AccountBackendDetect})
				})
			})
		})
	})
}

func (s *Shell) protonCapabilitiesRow(caps state.ProtonCapabilities) {
	item := func(label string, ok bool) {
		text := Localize("未检测到")
		color := muted
		if ok {
			text = Localize("已检测到")
			color = s.toneText()
		}
		ui.Row().Style(style.Height(26), style.Padding(0, 9), style.Radius(13), style.Gap(5), style.Align(style.Center), style.Background(bezel), style.BorderWidth(1), style.BorderColor(hairline)).Children(func() {
			ui.Text(Localize(label)).Style(style.FontSize(11.5), style.TextColor(muted))
			ui.Text(text).Style(style.FontSize(11.5), style.TextColor(color), style.FontWeight(600))
		})
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(func() {
		item("Gamescope", caps.HasGamescope)
		item("GameMode", caps.HasGameMode)
		item("MangoHud", caps.HasMangoHud)
		item("ntsync", caps.HasNTSync)
		item("NVIDIA", caps.HasNVIDIA)
		item("混合显卡", caps.HybridGraphics)
		item("Wayland 会话", caps.HasWaylandSession)
	})
}
