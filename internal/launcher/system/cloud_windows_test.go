// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCloudPanicOnlyProjectFrames(t *testing.T) {
	dir := t.TempDir()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("原异常必须继续传播")
			}
		}()
		defer CloudPanic(dir)
		panic("private_message")
	}()
	_, s := CloudDiagnostics(dir)
	if !strings.Contains(s, "TestCloudPanicOnlyProjectFrames") || strings.Contains(s, "private_message") {
		t.Fatal("异常记录应仅含函数名")
	}
	path := filepath.Join(dir, cloudFile)
	then := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
	if _, s := CloudDiagnostics(dir); s != "" {
		t.Fatal("过期信息仍参与上报")
	}
	if err := os.WriteFile(path, []byte("D:/private"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, s := CloudDiagnostics(dir); s != "" {
		t.Fatal("意外路径参与上报")
	}
}
