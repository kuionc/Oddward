// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego"
)

// 仅便携包在链接时设置此相对路径，普通构建交给 MyGo 加载系统库。
var portableGTK string

const (
	gtkProbeArg   = "--oddward-probe-gtk"
	useSystemGTK  = 0
	useSystemGIO  = 20
	useBundledGTK = 21
	loadFlags     = purego.RTLD_NOW | purego.RTLD_GLOBAL
)

// 在独立进程试加载，避免旧 GTK 或部分加载的 GLib 占用主进程中的同名库。
// 正常路径保留 MyGo 的 Wayland 加载顺序，GStreamer 也能使用系统 GLib。
func probeGTK(bundled string) int {
	gtk, err := purego.Dlopen("libgtk-4.so.1", loadFlags)
	if err == nil {
		check, err := purego.Dlsym(gtk, "gtk_check_version")
		if err == nil {
			var checkVersion func(uint32, uint32, uint32) uintptr
			purego.RegisterFunc(&checkVersion, check)
			if checkVersion(4, 14, 0) == 0 {
				return useSystemGTK
			}
		}
		return useBundledGTK
	}

	// 仅缺 GTK 时，让系统 GIO 连带加载匹配的 GLib、GObject 和 GModule。
	// 用立即绑定确认包内 GTK 所需的符号都存在，否则整组回退。
	if _, err := purego.Dlopen("libgio-2.0.so.0", loadFlags); err == nil {
		if _, err := purego.Dlopen(bundled, loadFlags); err == nil {
			return useSystemGIO
		}
	}
	return useBundledGTK
}

func preparePortableGTK() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bundled := filepath.Join(filepath.Dir(exe), portableGTK)
	if len(os.Args) == 2 && os.Args[1] == gtkProbeArg {
		os.Exit(probeGTK(bundled))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = exec.CommandContext(ctx, exe, gtkProbeArg).Run()
	if err == nil {
		return nil
	}
	// 只在本进程保持所选库的句柄，子进程继续使用宿主的库搜索路径。
	var exit *exec.ExitError
	systemGIO := errors.As(err, &exit) && exit.ExitCode() == useSystemGIO
	if systemGIO {
		if _, err := purego.Dlopen("libgio-2.0.so.0", loadFlags); err != nil {
			return err
		}
	}
	if _, err := purego.Dlopen(bundled, loadFlags); err != nil {
		return err
	}
	if !systemGIO {
		useBundledGIOForPlugins()
	}
	return nil
}

// 外部扫描器无法使用已加载的包内 GIO，会将依赖它的格式识别和解码插件标为不可用。
// 在 MyGo 首次初始化 GStreamer 前改为进程内扫描。视频运行库可选，缺失时仍可开窗。
func useBundledGIOForPlugins() {
	gst, err := purego.Dlopen("libgstreamer-1.0.so.0", loadFlags)
	if err != nil {
		return
	}
	setter, err := purego.Dlsym(gst, "gst_registry_fork_set_enabled")
	if err != nil {
		return
	}
	var setForkEnabled func(int32)
	purego.RegisterFunc(&setForkEnabled, setter)
	setForkEnabled(0)
}
