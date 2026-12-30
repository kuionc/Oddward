// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcherfiles"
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
		return launch.ValidateLayoutLaunchWithPrefix(root, u.Layout, u.LaunchPrefix)
	}
	return nil
}

// 旧版首装没有元数据计划，用组件目录区分启动器安装和纯资源事务。
func hasRuntimeComponents(r *txnRoots) bool {
	_, staged := r.work.Lstat("components/NTELauncher")
	_, installed := r.install.Lstat("NTELauncher")
	return !errors.Is(staged, os.ErrNotExist) || !errors.Is(installed, os.ErrNotExist)
}

func finishFreshInstall(ctx context.Context, r *txnRoots, j *txnJournal, in TxnInput, plan *OfficialMetadataUpdate) error {
	prefix := ""
	if plan != nil {
		if plan.Layout != gamelayout.Flat {
			return ErrInvalidState
		}
		prefix = plan.LaunchPrefix
	}
	if err := installRuntimeComponents(r, j.Root, in, prefix); err != nil {
		return err
	}
	if plan != nil {
		if err := plan.Apply(ctx, j.Root, j.Candidate); err != nil {
			return err
		}
	} else {
		// 旧版首装日志只保存了校验过的引导文件，恢复时据此补齐启动配置。
		data, err := stateReadBounded(r.install, "Client/WindowsNoEditor/PatcherConfig/Patch_Windows.json")
		if err != nil {
			return err
		}
		var cfg struct {
			Branch       string `json:"branchName"`
			UpdateBranch string `json:"updateBranchName"`
		}
		if json.Unmarshal(data, &cfg) != nil || cfg.Branch != j.Candidate.Branch {
			return ErrInvalidState
		}
		if err := syncOfficialPatcherConfig(r.install, gamelayout.Flat, cfg.Branch, cfg.UpdateBranch, false); err != nil {
			return err
		}
	}
	if err := syncOfficialMetadataParents(r.install); err != nil {
		return err
	}
	return launch.ValidateLayoutLaunchWithPrefix(j.Root, gamelayout.Flat, prefix)
}

// 首装可以在移动组件和写入桥接指针之间中断。续提时重新核对组件并重写指针。
func installRuntimeComponents(r *txnRoots, root string, in TxnInput, prefix string) error {
	const staged = "components/NTELauncher"
	if err := txnSafe(r.work, staged, false); err == nil {
		if _, err := r.install.Lstat("NTELauncher"); err == nil {
			return ErrInvalidState
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := r.install.Rename(r.workRel+"/"+staged, "NTELauncher"); err != nil {
			return err
		}
		if err := txnCheckpoint(in, "after-runtime-rename"); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncExistingRootDirs(r.work, map[string]bool{"components": true}); err != nil {
		return err
	}
	dirs := map[string]bool{}
	for _, file := range launcherfiles.Required {
		name := "NTELauncher" + file
		stamp, err := txnStatStamp(r.install, name)
		if err != nil {
			return err
		}
		if stamp.Size == 0 {
			return ErrInvalidState
		}
		addSyncDirAncestors(dirs, path.Dir(name))
	}
	pointer := gamelayout.PointerRel(gamelayout.Flat)
	if err := txnSafe(r.install, pointer, true); err != nil {
		return err
	}
	if err := launcherfiles.WritePointerWithPrefix(root, prefix); err != nil {
		return err
	}
	addSyncDirAncestors(dirs, path.Dir(pointer))
	return syncRootDirectories(r.install, dirs)
}
