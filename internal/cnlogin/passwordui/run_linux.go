// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

// Package passwordui shows Oddward's standalone MyGo password prompt helper
// for unlocking the Bitwarden account-key backend before the main window
// exists. The password travels only over the child's private stdin/stdout
// pipes; it is never written to disk or passed in argv or the environment.
package passwordui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/uitext"
)

// Mode is the internal executable role argument that shows the prompt.
const Mode = "--account-password-ui"

const (
	maxPromptBytes = 4 << 10
	maxResultBytes = 64 << 10
)

type response struct {
	Password string `json:"password"`
}

// Run handles the isolated password prompt role. When handled is true the
// caller exits with code without initializing the main launcher UI.
func Run(args []string) (handled bool, code int) {
	if len(args) == 0 || args[0] != Mode {
		return false, 0
	}
	if len(args) != 1 {
		return true, 1
	}
	prompt := defaultPrompt
	if data, err := io.ReadAll(io.LimitReader(os.Stdin, maxPromptBytes+1)); err == nil && len(data) <= maxPromptBytes {
		if text := strings.TrimSpace(string(data)); text != "" {
			prompt = text
		}
		clear(data)
	}
	password, ok := runPrompt(prompt)
	if !ok || password == "" {
		return true, 1
	}
	payload, err := json.Marshal(response{Password: password})
	if err != nil {
		return true, 1
	}
	_, writeErr := os.Stdout.Write(payload)
	clear(payload)
	if writeErr != nil {
		return true, 1
	}
	return true, 0
}

const defaultPrompt = "请输入 Bitwarden 主密码以解锁 Oddward 账户密钥。\n密码只用于本机解锁，不会写入磁盘。"

func runPrompt(prompt string) (string, bool) {
	password := ui.NewSignal("")
	errText := ui.NewSignal("")
	var (
		win       *mygo.Window
		result    string
		submitted bool
	)
	submit := func() {
		value := password.Get()
		if value == "" {
			errText.Set("请输入主密码")
			return
		}
		result = value
		password.Set("")
		submitted = true
		if win != nil {
			win.Close()
		}
		mygo.App.Quit()
	}
	cancel := func() {
		password.Set("")
		if win != nil {
			win.Close()
		}
		mygo.App.Quit()
	}
	page := style.Of(style.Padding(22), style.Gap(12), style.Background(style.RGB(13, 18, 24)))
	titleStyle := style.Of(style.FontSize(16), style.FontWeight(style.Bold), style.TextColor(style.RGB(255, 255, 255)))
	bodyStyle := style.Of(style.FontSize(13), style.TextColor(style.RGB(199, 208, 218)))
	errStyle := style.Of(style.FontSize(12), style.TextColor(style.RGB(255, 138, 128)))
	uitext.Register()
	mygo.App.OnWindowAllClosed(func() { mygo.App.Quit() })
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "Oddward 账户解锁",
			Width:             460,
			Height:            240,
			DisableResize:     true,
			DisableMaximize:   true,
			DisableMinimize:   true,
			DisableFullScreen: true,
			BackgroundColor:   "#0D1218",
			Content: ui.View(func() {
				ui.Column().Style(page).Children(func() {
					ui.Text("解锁 Bitwarden").Style(titleStyle)
					ui.Text(prompt).Style(bodyStyle)
					ui.TextInput(password).
						Placeholder("Bitwarden 主密码").
						Password(true).
						OnSubmit(submit).
						AutoFocus().
						Style(style.Of(style.Height(38)))
					ui.Text(errText).Style(errStyle)
					ui.Row().Style(style.Of(style.Gap(10))).Children(func() {
						ui.Button("取消").OnClick(cancel)
						ui.PrimaryButton("解锁").OnClick(submit)
					})
				})
			}),
		})
		if win == nil {
			mygo.App.Quit()
		}
	})
	if err := mygo.App.Run(); err != nil {
		return "", false
	}
	return result, submitted
}

// Request spawns the helper executable, sends the prompt text and waits for
// the password or cancellation. Env optionally replaces the helper process
// environment; nil inherits the current environment. Cancelling or a helper
// failure returns an error so the account backend can fall back to an
// in-memory session.
func Request(ctx context.Context, executable, prompt string, env []string) (string, error) {
	if strings.TrimSpace(executable) == "" {
		return "", errors.New("password prompt: missing executable")
	}
	cmd := exec.CommandContext(ctx, executable, Mode)
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdin = strings.NewReader(prompt)
	var out limitedBuffer
	out.limit = maxResultBytes
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		out.clear()
		return "", errors.New("password prompt cancelled")
	}
	defer out.clear()
	var resp response
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		return "", errors.New("password prompt returned invalid response")
	}
	if resp.Password == "" {
		return "", errors.New("password prompt cancelled")
	}
	return resp.Password, nil
}

// limitedBuffer bounds helper output so a broken helper cannot exhaust memory.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		return 0, errors.New("password prompt output too large")
	}
	if len(p) > remaining {
		b.buf.Write(p[:remaining])
		return remaining, errors.New("password prompt output too large")
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

func (b *limitedBuffer) clear() {
	clear(b.buf.Bytes())
	b.buf.Reset()
}
