// SPDX-License-Identifier: GPL-3.0-or-later

// Package gamelayout describes the on-disk resource layouts used by the
// official Neverness to Everness launcher and Oddward. Official FHD (极致)
// and HD (高清) editions keep their Client tree under fhd/ and hd/ so both
// quality packs can coexist; Oddward's own fresh installs and legacy builds
// keep Client at the installation root.
package gamelayout

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Flat is the legacy and Oddward-native layout with Client at the root.
	Flat = ""
	// FHD is the official 极致 / FHD resource directory.
	FHD = "fhd"
	// HD is the official 高清 / HD resource directory.
	HD = "hd"
)

const (
	clientDir       = "Client"
	contentDir      = "Client/WindowsNoEditor"
	executableRel   = "Client/WindowsNoEditor/HT/Binaries/Win64/HTGame.exe"
	pointerRel      = "Client/WindowsNoEditor/HT/Binaries/Win64/GameLauncher.config"
	patcherSDKBase  = "NTELauncher/UserData/Patcher"
	patcherConfig   = "NTELauncher/ResFilesM/1289/PatcherConfig"
	topPatcherCfg   = "NTELauncher/ResFilesM/1289/PatcherConfig/PatcherConfig.json"
	maxTopConfigLen = 64 << 10
)

// EditionDir maps a quality branch to its official resource directory.
// Older branches (such as PC_150) return Flat.
func EditionDir(branch string) string {
	switch strings.ToUpper(strings.TrimSpace(branch)) {
	case "PC_160_FHD":
		return FHD
	case "PC_160_HD":
		return HD
	default:
		return Flat
	}
}

// ValidDir reports whether dir is one of the supported resource layouts.
func ValidDir(dir string) bool {
	return dir == Flat || dir == FHD || dir == HD
}

// Dir returns the host directory containing the resource root for layout.
func Dir(root, layout string) string {
	if layout == Flat {
		return root
	}
	return filepath.Join(root, layout)
}

// ClientRel returns the Client directory relative to the installation root.
func ClientRel(layout string) string {
	if layout == Flat {
		return clientDir
	}
	return layout + "/" + clientDir
}

// ContentRel returns Client/WindowsNoEditor relative to the installation root.
func ContentRel(layout string) string {
	if layout == Flat {
		return contentDir
	}
	return layout + "/" + contentDir
}

// ExecutableRel returns HTGame.exe relative to the installation root.
func ExecutableRel(layout string) string {
	if layout == Flat {
		return executableRel
	}
	return layout + "/" + executableRel
}

// PointerRel returns GameLauncher.config relative to the installation root.
func PointerRel(layout string) string {
	if layout == Flat {
		return pointerRel
	}
	return layout + "/" + pointerRel
}

// PatcherSDKRel returns the official PatcherSDK directory relative to the
// installation root for layout.
func PatcherSDKRel(layout string) string {
	if layout == Flat {
		return patcherSDKBase + "/PatcherSDK"
	}
	return patcherSDKBase + "/" + layout + "/PatcherSDK"
}

// PatcherConfigDirRel returns the active PatcherConfig directory relative to
// the installation root for layout.
func PatcherConfigDirRel(layout string) string {
	if layout == Flat {
		return patcherConfig
	}
	return patcherConfig + "/" + layout
}

// TopBranch reads the active branch from the top-level official PatcherConfig
// when present. It never follows symlinks and bounds the read.
func TopBranch(root string) string {
	p := filepath.Join(root, filepath.FromSlash(topPatcherCfg))
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxTopConfigLen {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var cfg struct {
		Branch string `json:"branchName"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Branch)
}

func hasContent(root, layout string) bool {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(ContentRel(layout))))
	return err == nil && info.IsDir()
}

// Detect returns the resource layout present under root. A branch hint or the
// top-level official PatcherConfig selects between coexisting fhd and hd
// trees; otherwise fhd, hd and finally flat are probed.
func Detect(root, branch string) string {
	if root == "" {
		return Flat
	}
	if dir := EditionDir(branch); dir != Flat && hasContent(root, dir) {
		return dir
	}
	if dir := EditionDir(TopBranch(root)); dir != Flat && hasContent(root, dir) {
		return dir
	}
	for _, dir := range []string{FHD, HD} {
		if hasContent(root, dir) {
			return dir
		}
	}
	return Flat
}

// ResourceRoot returns the host directory holding the logical Client tree.
func ResourceRoot(root, branch string) string {
	return Dir(root, Detect(root, branch))
}

// Join prefixes a logical manifest path (Client/...) with layout for on-disk
// storage. Slash-separated paths are returned.
func Join(layout, logical string) string {
	logical = strings.TrimLeft(strings.ReplaceAll(logical, `\`, "/"), "/")
	if layout == Flat || logical == "" {
		return logical
	}
	if strings.HasPrefix(strings.ToLower(logical), strings.ToLower(layout)+"/") {
		return logical
	}
	return layout + "/" + logical
}

// Trim strips layout from a disk-relative path when it belongs to that layout.
func Trim(layout, rel string) string {
	rel = strings.TrimLeft(strings.ReplaceAll(rel, `\`, "/"), "/")
	if layout == Flat {
		return rel
	}
	if len(rel) > len(layout) && strings.EqualFold(rel[:len(layout)+1], layout+"/") {
		return rel[len(layout)+1:]
	}
	return rel
}

// PathLayout returns the supported resource layout encoded by a disk-relative
// path: Client/... is Flat, fhd/Client/... is FHD and hd/Client/... is HD.
// It returns ok=false for paths outside these three trees.
func PathLayout(rel string) (layout string, ok bool) {
	norm := strings.TrimLeft(strings.ReplaceAll(rel, `\`, "/"), "/")
	lower := strings.ToLower(norm)
	switch {
	case strings.HasPrefix(lower, FHD+"/"):
		return FHD, true
	case strings.HasPrefix(lower, HD+"/"):
		return HD, true
	case strings.HasPrefix(lower, "client/"):
		return Flat, true
	default:
		return Flat, false
	}
}

// IsPointerRel reports whether rel is a GameLauncher.config path in any
// supported layout.
func IsPointerRel(rel string) bool {
	norm := strings.TrimLeft(strings.ReplaceAll(rel, `\`, "/"), "/")
	for _, layout := range []string{Flat, FHD, HD} {
		if strings.EqualFold(norm, PointerRel(layout)) {
			return true
		}
	}
	return false
}
