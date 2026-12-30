// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

// OfficialMetadataUpdate is the serializable description of the official
// metadata sync a transaction must apply before publication. It is persisted in
// the journal before staging so an interrupted commit can be resumed with the
// same inputs instead of publishing files while leaving Patcher metadata behind.
type OfficialMetadataUpdate struct {
	Layout       string              `json:"layout"`
	Branch       string              `json:"branch"`
	Config       gameres.Config      `json:"config"`
	Manifest     gameres.ResList     `json:"manifest"`
	XML          gameres.ManifestXML `json:"xml"`
	SyncedTags   []gameres.TagGroup  `json:"syncedTags,omitempty"`
	StrictSwitch bool                `json:"strictSwitch,omitempty"`
	LaunchPrefix string              `json:"launchPrefix,omitempty"`
}

func (u *OfficialMetadataUpdate) Validate(candidate InstallRecord) error {
	if u == nil {
		return ErrInvalidState
	}
	if !gamelayout.ValidDir(u.Layout) || u.Branch == "" || u.Branch != candidate.Branch {
		return ErrInvalidState
	}
	// Flat installations may switch branches without moving into an edition
	// directory; non-flat layouts must match the target branch's edition.
	if u.Layout != gamelayout.Flat && u.Layout != gamelayout.EditionDir(candidate.Branch) {
		return ErrInvalidState
	}
	if candidate.Version == "" || u.Config.ResVersion != candidate.Version || candidate.ListHash == "" || u.Config.ListHash != candidate.ListHash {
		return ErrInvalidState
	}
	return nil
}

// Apply replays the persisted metadata sync and, for cross-layout switches,
// rechecks the target's official metadata and launch prerequisites.
func (u *OfficialMetadataUpdate) Apply(ctx context.Context, root string, candidate InstallRecord) error {
	if err := u.Validate(candidate); err != nil {
		return err
	}
	if err := SyncOfficialMetadataForLayout(ctx, root, u.Layout, u.Config, u.Manifest, u.Branch, u.XML, u.SyncedTags); err != nil {
		return err
	}
	if u.StrictSwitch {
		if err := VerifyOfficialLayoutForSwitch(root, u.Layout, u.Branch, u.Config.UpdateBranch); err != nil {
			return err
		}
		if err := launch.ValidateLayoutLaunchWithPrefix(root, u.Layout, u.LaunchPrefix); err != nil {
			return err
		}
	}
	return nil
}
