// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestWorldLocalPlanMatchesFullContentOnce(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	content := filepath.Join(source, "Client", "WindowsNoEditor", "HT")
	if err := os.MkdirAll(content, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"same": "yes", "wrong": "bad"} {
		if err := os.WriteFile(filepath.Join(content, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := OpenWorldRoots(source, target)
	if err != nil {
		t.Fatal(err)
	}
	defer roots.Close()
	obj := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum([]byte("yes"))), Size: 3}
	wrong := gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum([]byte("new"))), Size: 3}
	list := []gameres.Target{
		{Path: "Client/WindowsNoEditor/HT/missing", MD5: obj.MD5, Size: obj.Size},
		{Path: "Client/WindowsNoEditor/HT/same", MD5: obj.MD5, Size: obj.Size},
		{Path: "Client/WindowsNoEditor/HT/wrong", MD5: wrong.MD5, Size: wrong.Size},
	}
	got, err := roots.LocalObjects(context.Background(), list)
	if err != nil || len(got) != 1 || !got[obj] {
		t.Fatalf("本地复用 %v，错误 %v", got, err)
	}
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != 0 {
		t.Fatalf("目标目录变化 %v %v", entries, err)
	}
}
