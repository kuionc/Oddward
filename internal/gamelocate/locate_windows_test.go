// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package gamelocate

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectionCaseAndCleanSyntax(t *testing.T) {
	root := locateFixture(t)
	selected := strings.ToUpper(filepath.Join(root, "Client", "WindowsNoEditor", "HT", "Binaries", "Win64", "HTGame.exe"))
	got, err := Inspect(context.Background(), selected)
	if err != nil || !strings.EqualFold(got.Root, root) || got.SelectedKind != SelectedExecutable {
		t.Fatalf("Windows case-insensitive explicit exe selection must work: %+v %v", got, err)
	}
}
