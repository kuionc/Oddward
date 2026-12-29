// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

// LayoutBaseline is the read-only target-quality baseline recovered from an
// official PatcherSDK metadata pair. Targets are already prefixed with layout.
type LayoutBaseline struct {
	Targets  []InstallTarget
	Version  string
	ListHash string
}

// ReadLayoutBaseline reads the official PatcherSDK metadata for a standalone
// quality layout (fhd or hd) without touching the active Oddward install record.
// Missing metadata returns ok=false; partial, malformed, branch-mismatched or
// size-mismatched metadata fails closed instead of guessing a baseline.
func ReadLayoutBaseline(ctx context.Context, root, layout, branch string) (LayoutBaseline, bool, error) {
	if err := ctx.Err(); err != nil {
		return LayoutBaseline{}, false, err
	}
	if !gamelayout.ValidDir(layout) {
		return LayoutBaseline{}, false, ErrInvalidState
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return LayoutBaseline{}, false, err
	}
	defer r.Close()
	sdk := officialSDKDirRel(layout)
	cfgData, cfgErr := stateReadBounded(r, sdk+"config.xml")
	manifestData, manifestErr := stateReadBounded(r, sdk+"ResList.xml")
	if errors.Is(cfgErr, os.ErrNotExist) && errors.Is(manifestErr, os.ErrNotExist) {
		return LayoutBaseline{}, false, nil
	}
	if cfgErr != nil || manifestErr != nil {
		if cfgErr != nil && !errors.Is(cfgErr, os.ErrNotExist) {
			return LayoutBaseline{}, false, cfgErr
		}
		if manifestErr != nil && !errors.Is(manifestErr, os.ErrNotExist) {
			return LayoutBaseline{}, false, manifestErr
		}
		return LayoutBaseline{}, false, fmt.Errorf("%w: incomplete %s official metadata", ErrStaleState, layout)
	}
	cfg, err := gameres.ParseConfig(cfgData)
	if err != nil {
		return LayoutBaseline{}, false, fmt.Errorf("%w: %v", ErrStaleState, err)
	}
	if cfg.LocalBranch != "" && cfg.LocalBranch != branch {
		return LayoutBaseline{}, false, ErrStaleState
	}
	_, manifest, err := adoptParseManifest(manifestData)
	if err != nil {
		return LayoutBaseline{}, false, fmt.Errorf("%w: %v", ErrStaleState, err)
	}
	targets, err := adoptTargets(layout, manifest.Files, manifest.Packages)
	if err != nil {
		return LayoutBaseline{}, false, err
	}
	if mismatches, err := adoptCheckSizes(ctx, r, targets); err != nil {
		return LayoutBaseline{}, false, err
	} else if len(mismatches) > 0 {
		return LayoutBaseline{}, false, fmt.Errorf("%w: %s layout baseline differs on disk", ErrStaleState, layout)
	}
	return LayoutBaseline{Targets: targets, Version: cfg.ResVersion, ListHash: cfg.ListHash}, true, nil
}
