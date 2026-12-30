// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gameres"
)

// hasTagUpdate reports whether any optional tag managed by policy is advertised
// by remote config ad and either absent or outdated in installedTags.
func hasTagUpdate(ad gameres.Config, policy gameres.ResourcePolicy, installedTags map[string]string) bool {
	if len(ad.BaseVersionTags) == 0 || len(policy.Tags) == 0 {
		return false
	}
	remote := make(map[string]string, len(ad.BaseVersionTags))
	for _, ref := range ad.BaseVersionTags {
		if ref.Tag != "" && ref.Tag != "baseTag" && ref.Version != "" {
			remote[ref.Tag] = ref.Version
		}
	}
	if len(remote) == 0 {
		return false
	}
	for _, rule := range policy.Tags {
		remoteVer, advertised := remote[rule.Tag]
		if !advertised || !downloadVersion.MatchString(remoteVer) {
			continue
		}
		localVer := installedTags[rule.Tag]
		if localVer == "" {
			return true
		}
		if localVer != remoteVer && downloadVersion.MatchString(localVer) && downloadVersionNewer(remoteVer, localVer) {
			return true
		}
	}
	return false
}

func tagGroupBytes(tags []gameres.TagGroup) int64 {
	var total int64
	for _, tg := range tags {
		for _, f := range tg.Files {
			total += f.Size
		}
		for _, p := range tg.Packages {
			for _, e := range p.Entries {
				total += e.Size
			}
		}
	}
	return total
}

// scanExistingTagTargets checks unowned optional tag files already present on
// disk (for example downloaded earlier by the game or official launcher). Any
// regular non-reparse file matching the exact target size and MD5 is added to
// local.installed so planning reuses it in place instead of re-downloading.
func scanExistingTagTargets(ctx context.Context, root, layout string, selectedTags []gameres.TagGroup, local downloadLocal) {
	if root == "" || len(selectedTags) == 0 || local.installed == nil {
		return
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer dir.Close()

	type candidate struct {
		path string
		obj  gameres.Object
	}
	seen := map[string]bool{}
	var toHash []candidate
	consider := func(path string, obj gameres.Object) {
		diskPath := gamelayout.Join(layout, path)
		key := strings.ToUpper(diskPath)
		if seen[key] {
			return
		}
		seen[key] = true
		if _, known := local.installed[key]; known {
			return
		}
		info, err := dir.Lstat(diskPath)
		if err != nil || !info.Mode().IsRegular() || downloadReparse(info) || info.Size() != obj.Size {
			return
		}
		toHash = append(toHash, candidate{path: diskPath, obj: obj})
	}
	for _, tg := range selectedTags {
		for _, f := range tg.Files {
			consider(f.Path, gameres.Object{MD5: f.MD5, Size: f.Size})
		}
		for _, p := range tg.Packages {
			for _, e := range p.Entries {
				consider(e.Path, gameres.Object{MD5: e.MD5, Size: e.Size})
			}
		}
	}
	if len(toHash) == 0 {
		return
	}
	workers := min(8, max(2, runtime.NumCPU()), len(toHash))
	jobs := make(chan int, len(toHash))
	for i := range toHash {
		jobs <- i
	}
	close(jobs)
	matched := make([]bool, len(toHash))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			buf := make([]byte, 256<<10)
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				c := toHash[idx]
				if verifyRootFileMD5(ctx, dir, c.path, c.obj, buf) {
					matched[idx] = true
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	for i, ok := range matched {
		if ok {
			local.installed[strings.ToUpper(toHash[i].path)] = toHash[i].obj
		}
	}
}

func verifyRootFileMD5(ctx context.Context, dir *os.Root, path string, want gameres.Object, buf []byte) bool {
	f, err := dir.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != want.Size {
		return false
	}
	h := md5.New()
	var total int64
	for {
		if ctx.Err() != nil {
			return false
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			total += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return false
		}
	}
	return total == want.Size && strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want.MD5)
}
