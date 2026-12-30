// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func officialSDKDirRel(layout string) string {
	return gamelayout.PatcherSDKRel(layout) + "/"
}

func recordLayout(root, branch string) string {
	return gamelayout.Detect(root, branch)
}

// targetsLayout validates that every target belongs to one resource layout and
// returns that layout. found is false for an empty target list.
func targetsLayout(targets []InstallTarget) (layout string, found bool, err error) {
	for _, target := range targets {
		got, ok := gamelayout.PathLayout(target.Path)
		if !ok {
			return "", false, gameres.ErrPathUnsafe
		}
		if !found {
			layout, found = got, true
			continue
		}
		if got != layout {
			return "", false, ErrInvalidState
		}
	}
	return layout, found, nil
}
