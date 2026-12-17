// SPDX-License-Identifier: GPL-3.0-or-later
package launch

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
)

func TestStartRejectsAnotherValidBuild(t *testing.T) {
	f := newFakeInstall(t)
	ctx := context.Background()
	// Both snapshots independently pass the resolver. The host, however, was
	// prepared for the first pair and must not start with the second.
	resolve := func(_ context.Context, _ Info, a, b string) (cnproto.Profile, error) {
		return cnproto.Profile{Name: "fixture", SDKVersion: "2.0.9.0", LauncherSHA256: a, BridgeSHA256: b}, nil
	}
	p, err := prepare(ctx, f.root, resolve, func(context.Context) error { return nil }, `Local\Oddward.Launch.Changed.`+filepath.Base(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	writeFile(t, f.bridge, "new approved build")
	if game, err := p.Start(ctx, Options{PipeName: "invalid\\name"}); game != nil || !errors.Is(err, ErrUnsupportedSDK) {
		t.Fatalf("changed pair reached plan: %v", err)
	}
}
