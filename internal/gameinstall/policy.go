// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"io"
	"os"
	"strings"

	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

const (
	officialConfigINIRel = "NTELauncher/Config/Config.ini"
	policyFileMaxBytes   = 2 << 20
)

// ResourcePolicy reads official 1.6 tag rules (MoviesTag + ManageResTag) from
// NTELauncher/Config/Config.ini when present, falling back to the observed
// official 1.6 defaults while honoring local player-deleted lists (notneed.data
// and managerestagdelete.data) inside root.
func ResourcePolicy(root string) gameres.ResourcePolicy {
	if root == "" {
		return gameres.DefaultResourcePolicy(nil)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return gameres.DefaultResourcePolicy(nil)
	}
	defer dir.Close()
	layout := gamelayout.Detect(root, "")
	readFile := func(rel string) ([]byte, error) {
		rel = strings.TrimLeft(strings.ReplaceAll(rel, `\`, "/"), "/")
		if rel == "" {
			return nil, os.ErrNotExist
		}
		info, err := dir.Lstat(rel)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || txnSafe(dir, rel, false) != nil || info.Size() > policyFileMaxBytes {
			return nil, gameres.ErrPathUnsafe
		}
		f, err := dir.Open(rel)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, policyFileMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > policyFileMaxBytes {
			return nil, gameres.ErrPathUnsafe
		}
		return data, nil
	}
	readLocal := func(relPath string) ([]byte, error) {
		rel := strings.TrimLeft(strings.ReplaceAll(relPath, `\`, "/"), "/")
		if strings.HasPrefix(strings.ToLower(rel), "client/windowsnoeditor/") {
			rel = gamelayout.Join(layout, rel)
		}
		return readFile(rel)
	}
	if iniData, err := readFile(officialConfigINIRel); err == nil && len(iniData) > 0 {
		return gameres.ParseOfficialResourcePolicy(iniData, readLocal)
	}
	return gameres.DefaultResourcePolicy(readLocal)
}

// A player may clean up optional resources between two launcher operations.
// Never treat an exclusion as permission to remove or verify a base file.
func (r InstallRecord) ExcludesTarget(policy gameres.ResourcePolicy, path string) bool {
	tag := r.TargetTags[path]
	if tag == "" {
		return false
	}
	rule, ok := policy.RuleFor(tag)
	return !ok || rule.Excludes(path)
}

func (r *InstallRecord) SetTargetTag(path, tag string) {
	if tag == "" {
		return
	}
	if r.TargetTags == nil {
		r.TargetTags = map[string]string{}
	}
	r.TargetTags[path] = tag
}
