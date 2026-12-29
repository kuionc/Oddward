// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import "github.com/nerv-base/Oddward/internal/gamelayout"

func officialSDKDirRel(layout string) string {
	return gamelayout.PatcherSDKRel(layout) + "/"
}

func recordLayout(root, branch string) string {
	return gamelayout.Detect(root, branch)
}
