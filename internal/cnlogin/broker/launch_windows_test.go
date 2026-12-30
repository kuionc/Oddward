//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package broker

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
)

func TestLaunchOwnedOptionsKeepArgumentsOnlyFraming(t *testing.T) {
	pid := func() uint32 { return 4242 }
	opts := launchOwnedOptions(`\\.\pipe\Oddward.Test`, pid)
	if opts.IncludeImage {
		t.Fatal("elevated broker launch must not prepend argv[0] to HTGame.exe")
	}
	if opts.PipeName != `\\.\pipe\Oddward.Test` || opts.ConnectedClientPID == nil || opts.ConnectedClientPID() != 4242 {
		t.Fatalf("unexpected launch options: %+v", opts)
	}
	root := t.TempDir()
	plan, err := launch.BuildPlan(launch.BuildOptions{
		Root: root, Bridge: filepath.Join(root, "WPGameClientSDK_64.dll"), PipeName: opts.PipeName,
		LogDirectory: filepath.Join(root, "logs"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plan.CommandLine, launch.RequiredArguments) {
		t.Fatalf("command line is not arguments-only: %q", plan.CommandLine)
	}
}
