// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"errors"
	"os"

	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gamelocate"
	"github.com/nerv-base/Oddward/internal/gameres"
)

// ReadOfficialVersion reads the patcher's installed version for an inspected
// installation. It supplies a version hint, never verified resource targets.
func ReadOfficialVersion(found gamelocate.Installation) (string, error) {
	version, _, err := ReadOfficialVersions(found)
	return version, err
}

// ReadOfficialVersions reads base and optional versions from the same
// patcher snapshot. These are hints only, not verification evidence.
func ReadOfficialVersions(found gamelocate.Installation) (string, map[string]string, error) {
	cfg, err := readOfficialConfig(found)
	if err != nil {
		return "", nil, err
	}
	if len(cfg.BaseVersionTags) == 0 {
		return cfg.ResVersion, nil, nil
	}
	out := make(map[string]string, len(cfg.BaseVersionTags))
	for _, ref := range cfg.BaseVersionTags {
		if ref.Tag != "" && ref.Tag != "baseTag" && ref.Version != "" {
			out[ref.Tag] = ref.Version
		}
	}
	if len(out) == 0 {
		return cfg.ResVersion, nil, nil
	}
	return cfg.ResVersion, out, nil
}

func readOfficialConfig(found gamelocate.Installation) (gameres.Config, error) {
	root, err := os.OpenRoot(found.Root)
	if err != nil {
		return gameres.Config{}, err
	}
	defer root.Close()
	layout := found.Layout
	if !gamelayout.ValidDir(layout) {
		layout = recordLayout(found.Root, found.Branch)
	}
	data, err := stateReadBounded(root, officialSDKDirRel(layout)+"config.xml")
	if layout != gamelayout.Flat && errors.Is(err, os.ErrNotExist) {
		data, err = stateReadBounded(root, officialSDKDirRel(gamelayout.Flat)+"config.xml")
	}
	if err != nil {
		return gameres.Config{}, err
	}
	cfg, err := gameres.ParseConfig(data)
	if err != nil {
		return gameres.Config{}, err
	}
	if cfg.LocalBranch != "" && cfg.LocalBranch != found.Branch {
		return gameres.Config{}, ErrStaleState
	}
	return cfg, nil
}
