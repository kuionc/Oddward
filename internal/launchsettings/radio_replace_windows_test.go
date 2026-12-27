// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package launchsettings_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/nerv-base/Oddward/internal/launchsettings"
)

func TestRadioAtomicReplaceFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "radio-v1.json")
	if err := launchsettings.SaveRadio(path, launchsettings.Radio{Brightness: 80}); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, path)
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// 允许读取现有文件，模拟其他程序暂时阻止替换。
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	updated := launchsettings.Radio{Brightness: 40}
	saveErr := launchsettings.SaveRadio(path, updated)
	if err := windows.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(saveErr, windows.ERROR_SHARING_VIOLATION) && !errors.Is(saveErr, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("SaveRadio() error = %v; want replacement failure", saveErr)
	}
	requireFile(t, path, before)
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("replacement left unexpected files: %v, %v", entries, err)
	}
	if err := launchsettings.SaveRadio(path, updated); err != nil {
		t.Fatal(err)
	}
	if got, err := launchsettings.LoadRadio(path); err != nil || !reflect.DeepEqual(got, updated) {
		t.Fatalf("LoadRadio() after retry = %+v, %v; want %+v", got, err, updated)
	}
}
