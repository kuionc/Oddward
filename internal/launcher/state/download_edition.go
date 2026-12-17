// SPDX-License-Identifier: GPL-3.0-or-later

package state

const (
	GameEditionFHD = "PC_160_FHD"
	GameEditionHD  = "PC_160_HD"
)

// GameEditionLabel returns the user-facing quality edition label for a branch.
// Unknown or legacy branches (such as PC_150) return empty string.
func GameEditionLabel(branch string) string {
	switch branch {
	case GameEditionFHD:
		return "极致"
	case GameEditionHD:
		return "高清"
	default:
		return ""
	}
}

// GameEditionAlternate returns the counterpart quality edition branch for
// supported dual-edition branches.
func GameEditionAlternate(branch string) (string, bool) {
	switch branch {
	case GameEditionFHD:
		return GameEditionHD, true
	case GameEditionHD:
		return GameEditionFHD, true
	default:
		return "", false
	}
}

func validGameEdition(branch string) bool {
	return branch == GameEditionFHD || branch == GameEditionHD
}

func effectiveInstallBranch(branch string) string {
	if validGameEdition(branch) {
		return branch
	}
	return GameEditionFHD
}

// GameEditionTitle includes the identifier used by the official picker.
func GameEditionTitle(branch string) string {
	switch branch {
	case GameEditionFHD:
		return GameEditionLabel(branch) + " · FHD"
	case GameEditionHD:
		return GameEditionLabel(branch) + " · HD"
	default:
		return ""
	}
}

func CanSelectGameEdition(m Model) bool {
	return CanSelectInstallPath(m) && (m.Managed.Root == "" || DownloadNetworkBlocked(m) == "")
}
