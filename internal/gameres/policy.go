// SPDX-License-Identifier: GPL-3.0-or-later

package gameres

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// TagRule selects one optional PatcherSDK tag group (for example MoviesTag or
// ManageResTag) and filters out files excluded by ignoreList globs or local
// player-deleted resource lists (notneed.data / managerestagdelete.data).
type TagRule struct {
	Tag          string
	ExcludeGlobs []string
	ExcludePaths map[string]bool
}

// ResourcePolicy describes which optional tag groups are managed alongside
// baseTag during install, update, preload, and official metadata sync.
type ResourcePolicy struct {
	Tags []TagRule
}

// IncludesTag reports whether policy manages the named tag group.
func (p ResourcePolicy) IncludesTag(tag string) bool {
	for _, r := range p.Tags {
		if r.Tag == tag {
			return true
		}
	}
	return false
}

// RuleFor returns the rule for tag when managed by policy.
func (p ResourcePolicy) RuleFor(tag string) (TagRule, bool) {
	for _, r := range p.Tags {
		if r.Tag == tag {
			return r, true
		}
	}
	return TagRule{}, false
}

// Excludes reports whether a manifest target path (either Client/WindowsNoEditor/...
// or relative HT/...) is excluded by rule.
func (r TagRule) Excludes(rawPath string) bool {
	full := canonicalClientPath(rawPath)
	if full == "" {
		return false
	}
	upper := strings.ToUpper(full)
	if r.ExcludePaths[upper] {
		return true
	}
	for _, pattern := range r.ExcludeGlobs {
		if matchPolicyGlob(pattern, upper) {
			return true
		}
	}
	return false
}

// FilterTagGroup returns a copy of tg containing only non-excluded files and
// package entries.
func (r TagRule) FilterTagGroup(tg TagGroup) TagGroup {
	out := TagGroup{Version: tg.Version, Tag: tg.Tag}
	for _, f := range tg.Files {
		if !r.Excludes(f.Path) {
			out.Files = append(out.Files, f)
		}
	}
	for _, p := range tg.Packages {
		var kept []Entry
		for _, e := range p.Entries {
			if !r.Excludes(e.Path) {
				kept = append(kept, e)
			}
		}
		if len(kept) > 0 {
			out.Packages = append(out.Packages, Package{Pak: p.Pak, Entries: kept})
		}
	}
	return out
}

// FilterTags selects and filters tag groups in document order according to p.
func (p ResourcePolicy) FilterTags(tags []TagGroup) []TagGroup {
	if len(p.Tags) == 0 || len(tags) == 0 {
		return nil
	}
	var out []TagGroup
	for _, tg := range tags {
		rule, ok := p.RuleFor(tg.Tag)
		if !ok {
			continue
		}
		// Even an entirely excluded group has a processed version.
		out = append(out, rule.FilterTagGroup(tg))
	}
	return out
}

// DefaultResourcePolicy returns the observed official 1.6 launcher tag policy
// (MoviesTag + ManageResTag excluding TagPatchPaks/*) while respecting local
// player cleanup lists if readFile returns them.
func DefaultResourcePolicy(readFile func(relPath string) ([]byte, error)) ResourcePolicy {
	const defaultINI = `[Game]
ResourceTags=Movies:MoviesTag;ManageRes:ManageResTag
ResourceTagsAction=1

[Movies]
localListFile=/WindowsNoEditor/HT/Content/PatchPaks/notneed.data
subPath=/HT/Content/
mappingRule={"/FFMpeg/":"/FFMpeg_Mana/",".mp4":".usm"}

[ManageRes]
localListFile=/WindowsNoEditor/HT/Content/PatchPaks/managerestagdelete.data
subPath=/HT/Content/
ignoreList=/WindowsNoEditor/HT/Content/TagPatchPaks/*
`
	return ParseOfficialResourcePolicy([]byte(defaultINI), readFile)
}

// ParseOfficialResourcePolicy parses NTELauncher/Config/Config.ini ResourceTags
// and per-section ignoreList / localListFile / subPath / mappingRule directives.
// When Config.ini omits ResourceTags (for example an older pre-1.6 Config.ini),
// it falls back to DefaultResourcePolicy so 1.6 updates still manage MoviesTag
// and ManageResTag cleanly while pre-1.6 manifests without those tags are unaffected.
func ParseOfficialResourcePolicy(configINI []byte, readFile func(relPath string) ([]byte, error)) ResourcePolicy {
	sections := parseSimpleINI(configINI)
	gameSec := sections["GAME"]
	rawTags := strings.TrimSpace(gameSec["RESOURCETAGS"])
	if rawTags == "" {
		return DefaultResourcePolicy(readFile)
	}
	action := strings.TrimSpace(gameSec["RESOURCETAGSACTION"])
	if action != "" && action != "1" {
		return ResourcePolicy{}
	}
	var rules []TagRule
	seenTag := map[string]bool{}
	for _, item := range strings.Split(rawTags, ";") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		secName, tagName, ok := strings.Cut(item, ":")
		if !ok {
			continue
		}
		secName = strings.TrimSpace(secName)
		tagName = strings.TrimSpace(tagName)
		if secName == "" || tagName == "" || seenTag[tagName] {
			continue
		}
		seenTag[tagName] = true
		sec := sections[strings.ToUpper(secName)]
		rule := TagRule{Tag: tagName}
		if ignoreRaw := strings.TrimSpace(sec["IGNORELIST"]); ignoreRaw != "" {
			for _, pat := range strings.Split(ignoreRaw, ";") {
				if norm := normalizePolicyGlob(pat); norm != "" {
					rule.ExcludeGlobs = append(rule.ExcludeGlobs, norm)
				}
			}
		}
		if localFile := strings.TrimSpace(sec["LOCALLISTFILE"]); localFile != "" && readFile != nil {
			rel := canonicalClientPath(localFile)
			if rel != "" {
				if data, err := readFile(rel); err == nil && len(data) > 0 {
					rule.ExcludePaths = parsePolicyLocalList(data, sec["SUBPATH"], sec["MAPPINGRULE"])
				}
			}
		}
		rules = append(rules, rule)
	}
	return ResourcePolicy{Tags: rules}
}

func parseSimpleINI(data []byte) map[string]map[string]string {
	sections := map[string]map[string]string{}
	cur := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "\xef\xbb\xbf")
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.ToUpper(strings.TrimSpace(line[1 : len(line)-1]))
			if sections[cur] == nil {
				sections[cur] = map[string]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || cur == "" {
			continue
		}
		k = strings.ToUpper(strings.TrimSpace(k))
		if k != "" {
			sections[cur][k] = strings.TrimSpace(v)
		}
	}
	return sections
}

func parsePolicyLocalList(data []byte, subPath, mappingRuleJSON string) map[string]bool {
	var mapping map[string]string
	if strings.TrimSpace(mappingRuleJSON) != "" {
		_ = json.Unmarshal([]byte(mappingRuleJSON), &mapping)
	}
	// Apply longer keys first for deterministic replacements.
	keys := make([]string, 0, len(mapping))
	for k := range mapping {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	// Single-pass replacement prevents one mapping from recursively expanding
	// the output of a previous mapping.
	var pairs []string
	for _, k := range keys {
		if len(k) <= 256 && len(mapping[k]) <= 256 {
			pairs = append(pairs, k, mapping[k])
		}
	}
	replace := strings.NewReplacer(pairs...)
	sub := strings.Trim(strings.ReplaceAll(strings.TrimSpace(subPath), `\`, "/"), "/")
	out := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || len(line) > 4096 || strings.ContainsRune(line, 0) {
			continue
		}
		p := strings.ReplaceAll(line, `\`, "/")
		p = replace.Replace("/" + strings.TrimLeft(p, "/"))
		p = strings.TrimLeft(p, "/")
		lower := strings.ToLower(p)
		if !strings.HasPrefix(lower, "client/") && !strings.HasPrefix(lower, "windowsnoeditor/") {
			if sub != "" && !strings.HasPrefix(lower, strings.ToLower(sub)+"/") {
				p = sub + "/" + p
			}
		}
		if full := canonicalClientPath(p); full != "" {
			out[strings.ToUpper(full)] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func canonicalClientPath(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "client/windowsnoeditor/"):
	case strings.HasPrefix(lower, "windowsnoeditor/"):
		s = "Client/" + s
	case strings.HasPrefix(lower, "client/"):
		return ""
	default:
		s = "Client/WindowsNoEditor/" + s
	}
	norm, err := NormalizePath(s)
	if err != nil {
		return ""
	}
	return norm
}

func normalizePolicyGlob(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "client/windowsnoeditor/"):
	case strings.HasPrefix(lower, "windowsnoeditor/"):
		s = "Client/" + s
	case strings.HasPrefix(lower, "client/"):
		return ""
	default:
		s = "Client/WindowsNoEditor/" + s
	}
	return strings.ToUpper(s)
}

func matchPolicyGlob(upperPattern, upperPath string) bool {
	if upperPattern == "" {
		return false
	}
	if strings.HasSuffix(upperPattern, "/*") {
		prefix := strings.TrimSuffix(upperPattern, "*")
		if strings.HasPrefix(upperPath, prefix) {
			return true
		}
	}
	if upperPattern == upperPath {
		return true
	}
	ok, err := path.Match(upperPattern, upperPath)
	return err == nil && ok
}
