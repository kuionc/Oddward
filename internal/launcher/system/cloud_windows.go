// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const cloudFile = "last-fault.txt"

var frameName = regexp.MustCompile("^[A-Za-z0-9._-]{1,48}$")

func CloudDiagnostics(dir string) (string, string) {
	system := fmt.Sprintf("win=%d;arch=amd64", windows.RtlGetVersion().BuildNumber)
	file, err := os.Open(filepath.Join(dir, cloudFile))
	if err != nil {
		return system, ""
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 180 || time.Since(stat.ModTime()) > 7*24*time.Hour {
		return system, ""
	}
	raw, err := io.ReadAll(io.LimitReader(file, 181))
	if err != nil || len(raw) > 180 {
		return system, ""
	}
	frames := strings.Split(string(raw), ",")
	if len(frames) > 6 {
		return system, ""
	}
	for _, frame := range frames {
		if !frameName.MatchString(frame) {
			return system, ""
		}
	}
	return system, string(raw)
}

// 仅保存主线程异常的项目函数名，不读取异常内容、参数、原始堆栈或磁盘日志。
func CloudPanic(dir string) {
	value := recover()
	if value == nil {
		return
	}
	defer func() { panic(value) }()
	var pcs [32]uintptr
	count := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:count])
	var names []string
	for {
		frame, more := frames.Next()
		if strings.HasPrefix(frame.Function, "github.com/nerv-base/Oddward/") || strings.HasPrefix(frame.Function, "main.") {
			name := filepath.Base(frame.Function)
			name = strings.NewReplacer("(", "", ")", "", "*", "").Replace(name)
			if frameName.MatchString(name) && len(strings.Join(names, ","))+len(name)+1 <= 180 {
				names = append(names, name)
			}
		}
		if !more || len(names) >= 6 {
			break
		}
	}
	if len(names) == 0 {
		return
	}
	f, err := os.CreateTemp(dir, ".fault-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strings.Join(names, ","))
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), filepath.Join(dir, cloudFile))
	}
}
