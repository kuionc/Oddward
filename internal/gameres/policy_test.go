// SPDX-License-Identifier: GPL-3.0-or-later

package gameres

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseOfficialResourcePolicyMatchesOfficial160ConfigINI(t *testing.T) {
	configINI := []byte(`[Game]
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
`)
	files := map[string][]byte{
		"Client/WindowsNoEditor/HT/Content/PatchPaks/notneed.data": []byte(
			"Movies/FFMpeg/Story/old_cutscene.mp4\r\n\n/Movies/FFMpeg/EP/skipped.mp4\n",
		),
		"Client/WindowsNoEditor/HT/Content/PatchPaks/managerestagdelete.data": []byte(
			"Paks/pakchunk9-Windows.ucas\n",
		),
	}
	policy := ParseOfficialResourcePolicy(configINI, func(rel string) ([]byte, error) {
		if b, ok := files[rel]; ok {
			return b, nil
		}
		return nil, os.ErrNotExist
	})
	if len(policy.Tags) != 2 {
		t.Fatalf("len(policy.Tags) = %d; want 2 (%+v)", len(policy.Tags), policy.Tags)
	}
	tags := []TagGroup{
		{
			Tag:     "MoviesTag",
			Version: "0.102.5",
			Files: []File{
				{Path: "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/Login2K-baitian.usm", MD5: strings.Repeat("1", 32), Size: 100},
				{Path: "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/Story/old_cutscene.usm", MD5: strings.Repeat("2", 32), Size: 200},
				{Path: "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/EP/skipped.usm", MD5: strings.Repeat("3", 32), Size: 300},
			},
		},
		{
			Tag:     "ManageResTag",
			Version: "0.101.5",
			Files: []File{
				{Path: "Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.ucas", MD5: strings.Repeat("4", 32), Size: 400},
				{Path: "Client/WindowsNoEditor/HT/Content/Paks/pakchunk9-Windows.ucas", MD5: strings.Repeat("5", 32), Size: 500},
				{Path: "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak", MD5: strings.Repeat("6", 32), Size: 600},
			},
		},
		{
			Tag:     "UnlistedTag",
			Version: "0.109.1",
			Files: []File{
				{Path: "Client/WindowsNoEditor/HT/Content/Paks/other.pak", MD5: strings.Repeat("7", 32), Size: 700},
			},
		},
	}
	selected := policy.FilterTags(tags)
	if len(selected) != 2 {
		t.Fatalf("len(selected) = %d; want 2 (%+v)", len(selected), selected)
	}
	if selected[0].Tag != "MoviesTag" || len(selected[0].Files) != 1 || selected[0].Files[0].Path != "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/Login2K-baitian.usm" {
		t.Fatalf("MoviesTag filtered = %+v", selected[0])
	}
	if selected[1].Tag != "ManageResTag" || len(selected[1].Files) != 1 || selected[1].Files[0].Path != "Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.ucas" {
		t.Fatalf("ManageResTag filtered = %+v", selected[1])
	}
}

func TestDefaultResourcePolicyExcludesTagPatchPaksAndRespectsLocalDeletes(t *testing.T) {
	policy := DefaultResourcePolicy(func(string) ([]byte, error) { return nil, errors.New("absent") })
	if len(policy.Tags) != 2 {
		t.Fatalf("DefaultResourcePolicy tags = %+v", policy.Tags)
	}
	if !policy.IncludesTag("MoviesTag") || !policy.IncludesTag("ManageResTag") || policy.IncludesTag("pakchunk101") {
		t.Fatalf("unexpected IncludesTag results for %+v", policy)
	}
	tags := []TagGroup{{
		Tag:     "ManageResTag",
		Version: "0.101.5",
		Files: []File{
			{Path: "HT/Content/Paks/pakchunk8-Windows.ucas", MD5: strings.Repeat("a", 32), Size: 100},
			{Path: "HT/Content/TagPatchPaks/pakchunk102-Windows.pak", MD5: strings.Repeat("b", 32), Size: 200},
		},
	}}
	got := policy.FilterTags(tags)
	if len(got) != 1 || len(got[0].Files) != 1 || got[0].Files[0].Path != "HT/Content/Paks/pakchunk8-Windows.ucas" {
		t.Fatalf("FilterTags = %+v", got)
	}
}

func TestBuildPlanWithPolicyIncludesSelectedTagsAndUsesSectionPatches(t *testing.T) {
	baseObj := policyTestObj("base-payload")
	movieObj := policyTestObj("login-movie-payload")
	oldManageObj := policyTestObj("old-pakchunk6-payload")
	newManageObj := policyTestObj("new-pakchunk6-payload-v2")
	patchBlob := policyTestObj("patch-blob")
	ignoredObj := policyTestObj("ignored-tagpatchpak")

	m := &ResList{
		Version:   "1.6.6",
		Tag:       "baseTag",
		CheckHash: "27642b",
		Files: []File{
			{Path: "Client/WindowsNoEditor/HT/Content/Paks/core.pak", MD5: baseObj.MD5, Size: baseObj.Size},
		},
		Tags: []TagGroup{
			{
				Tag:     "MoviesTag",
				Version: "0.102.5",
				Files: []File{
					{Path: "Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/Login2K-baitian.usm", MD5: movieObj.MD5, Size: movieObj.Size},
				},
			},
			{
				Tag:     "ManageResTag",
				Version: "0.101.5",
				Files: []File{
					{Path: "Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.ucas", MD5: newManageObj.MD5, Size: newManageObj.Size},
					{Path: "Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak", MD5: ignoredObj.MD5, Size: ignoredObj.Size},
				},
			},
		},
	}
	g := &PatchGraph{
		Edges: []PatchEntry{
			{Old: oldManageObj, New: newManageObj, Blob: patchBlob, Version: "57d822", Section: "0.101.5"},
		},
	}
	local := policyTestLocal{
		installed: map[string]Object{
			"Client/WindowsNoEditor/HT/Content/Paks/core.pak":               baseObj,
			"Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.ucas": oldManageObj,
		},
	}
	policy := DefaultResourcePolicy(nil)
	plan, err := BuildPlanWithPolicy(m, g, local, Capabilities{PatchApply: true}, AvailabilitySnapshot{}, BudgetInput{VolumeFreeBytes: 10 << 30, CacheFreeBytes: 10 << 30}, policy)
	if err != nil {
		t.Fatalf("BuildPlanWithPolicy failed: %v", err)
	}
	if len(plan.Targets) != 3 {
		t.Fatalf("len(plan.Targets) = %d; want 3 (%+v)", len(plan.Targets), plan.Targets)
	}
	byPath := map[string]Target{}
	for _, tgt := range plan.Targets {
		byPath[tgt.Path] = tgt
	}
	if got := byPath["Client/WindowsNoEditor/HT/Content/Paks/core.pak"]; got.Action != ActionReuseInstalled || got.Tag != "" {
		t.Fatalf("core.pak = %+v", got)
	}
	if got := byPath["Client/WindowsNoEditor/HT/Content/Movies/FFMpeg_Mana/Login2K-baitian.usm"]; got.Action != ActionFull || got.Tag != "MoviesTag" {
		t.Fatalf("movie = %+v", got)
	}
	if got := byPath["Client/WindowsNoEditor/HT/Content/Paks/pakchunk6-Windows.ucas"]; got.Action != ActionPatch || got.Tag != "ManageResTag" || got.Route == nil || len(got.Route.Steps) != 1 || got.Route.Steps[0].Blob != patchBlob {
		t.Fatalf("pakchunk6 = %+v; want ActionPatch via section 0.101.5", got)
	}
	if _, ok := byPath["Client/WindowsNoEditor/HT/Content/TagPatchPaks/pakchunk101-Windows.pak"]; ok {
		t.Fatal("TagPatchPaks file should have been excluded by policy")
	}
}

func policyTestObj(s string) Object {
	sum := md5.Sum([]byte(s))
	return Object{MD5: hex.EncodeToString(sum[:]), Size: int64(len(s))}
}

type policyTestLocal struct {
	installed map[string]Object
	cached    map[Object]bool
}

func (l policyTestLocal) Identity(path string) (Object, bool) {
	o, ok := l.installed[path]
	return o, ok
}
func (l policyTestLocal) Trusted(path string, o Object) bool {
	got, ok := l.installed[path]
	return ok && got == o
}
func (l policyTestLocal) Cached(o Object) bool { return l.cached[o] }

func TestPolicyDeleteListHandlesUTF8BOMAndRelativeMoviePaths(t *testing.T) {
	policy := DefaultResourcePolicy(func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "/notneed.data") {
			return []byte("\xef\xbb\xbfFFMpeg/intro.mp4\n"), nil
		}
		return nil, os.ErrNotExist
	})
	rule, ok := policy.RuleFor("MoviesTag")
	if !ok || !rule.Excludes("HT/Content/FFMpeg_Mana/intro.usm") {
		t.Fatal("local exclusion not matched")
	}
}
