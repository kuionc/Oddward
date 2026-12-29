// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

// prefixManifestLayout maps logical Client/... manifest paths onto an
// official fhd/ or hd/ resource layout. Flat layouts are unchanged. The input
// slices are cloned so delivery metadata keeps its logical paths.
func prefixManifestLayout(manifest gameres.ResList, layout string) gameres.ResList {
	manifest.Files = append([]gameres.File(nil), manifest.Files...)
	manifest.Packages = append([]gameres.Package(nil), manifest.Packages...)
	for i := range manifest.Packages {
		manifest.Packages[i].Entries = append([]gameres.Entry(nil), manifest.Packages[i].Entries...)
	}
	manifest.Tags = cloneTagGroups(manifest.Tags)
	if layout == gamelayout.Flat {
		return manifest
	}
	for i := range manifest.Files {
		manifest.Files[i].Path = gamelayout.Join(layout, manifest.Files[i].Path)
	}
	for i := range manifest.Packages {
		for j := range manifest.Packages[i].Entries {
			manifest.Packages[i].Entries[j].Path = gamelayout.Join(layout, manifest.Packages[i].Entries[j].Path)
		}
	}
	for i := range manifest.Tags {
		for j := range manifest.Tags[i].Files {
			manifest.Tags[i].Files[j].Path = gamelayout.Join(layout, manifest.Tags[i].Files[j].Path)
		}
		for j := range manifest.Tags[i].Packages {
			for k := range manifest.Tags[i].Packages[j].Entries {
				manifest.Tags[i].Packages[j].Entries[k].Path = gamelayout.Join(layout, manifest.Tags[i].Packages[j].Entries[k].Path)
			}
		}
	}
	return manifest
}

func cloneTagGroups(tags []gameres.TagGroup) []gameres.TagGroup {
	out := make([]gameres.TagGroup, len(tags))
	for i := range tags {
		out[i] = tags[i]
		out[i].Files = append([]gameres.File(nil), tags[i].Files...)
		out[i].Packages = append([]gameres.Package(nil), tags[i].Packages...)
		for j := range out[i].Packages {
			out[i].Packages[j].Entries = append([]gameres.Entry(nil), tags[i].Packages[j].Entries...)
		}
	}
	return out
}
