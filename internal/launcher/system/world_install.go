// SPDX-License-Identifier: GPL-3.0-or-later
package system

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"slices"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gameres"
)

var worldCDNs = [...]string{"https://ntecdn1.perfectworld.com/clientRes", "https://ntecdn2.perfectworld.com/clientRes"}
var errWorldPreview = errors.New("国际服资源或下载需求已变化，请重新预览后确认")

type worldPreview struct {
	branch, version, listHash string
	bytes                     int64
	objects                   map[gameres.Object]bool
}

func (p worldPreview) permits(next worldPreview) bool {
	if next.branch != p.branch || next.version != p.version || next.listHash != p.listHash || next.bytes > p.bytes {
		return false
	}
	for obj := range next.objects {
		if !p.objects[obj] {
			return false
		}
	}
	return true
}

// 每个启动器实例只保留最近一次预览，确认时同时核对两个目录。
type worldPreviewKey struct {
	source, target string
}

func (b *GameDownloadBackend) approvedWorld(key worldPreviewKey) worldPreview {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.worldKey != key {
		return worldPreview{}
	}
	return b.worldPlan
}

func (b *GameDownloadBackend) clearWorld(key worldPreviewKey) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.worldKey == key {
		b.worldPlan = worldPreview{}
	}
}

type worldPlan struct {
	worldPreview
	localBytes, total int64
	inputs            map[gameres.Object]gameres.Source
}

func worldResourcePlan(delivery gameDelivery, targets []gameres.Target, local map[gameres.Object]bool) worldPlan {
	p := worldPlan{
		worldPreview: worldPreview{branch: delivery.Branch, version: delivery.Config.ResVersion, listHash: delivery.Config.ListHash, objects: make(map[gameres.Object]bool)},
		inputs:       make(map[gameres.Object]gameres.Source),
	}
	for _, t := range targets {
		object := gameres.Object{MD5: t.MD5, Size: t.Size}
		p.total += object.Size
		current, seen := p.inputs[object]
		if local[object] || !seen || current.Object != object && t.Full.Object == object {
			p.inputs[object] = t.Full
			if local[object] {
				p.inputs[object] = gameres.Source{Kind: gameres.SourceCAS, Object: object, Size: object.Size}
			}
		}
	}
	for object, input := range p.inputs {
		if local[object] {
			p.localBytes += object.Size
			continue
		}
		if !p.objects[input.Object] {
			p.objects[input.Object] = true
			p.bytes += input.Object.Size
		}
	}
	return p
}

// WorldInstall 预览或安装国际服正式版资源。进度以字节计，先计下载对象，
// 再计独立写入并校验通过的目标文件。总量为两个阶段之和。
func (b *GameDownloadBackend) WorldInstall(ctx context.Context, source, target string, apply bool, progress func(done, total int64)) (reuseBytes, downloadBytes int64, err error) {
	roots, err := gameinstall.OpenWorldRoots(source, target)
	if err != nil {
		return 0, 0, err
	}
	defer roots.Close()
	sourceID, targetID := roots.Identities()
	key := worldPreviewKey{source: sourceID, target: targetID}
	approved := b.approvedWorld(key)
	if apply && approved.listHash == "" {
		return 0, 0, errWorldPreview
	}

	remote := b.metadata()
	remote.roots = worldCDNs[:]
	delivery, err := remote.worldDelivery(ctx)
	if err != nil {
		return 0, 0, err
	}
	targets, err := gameres.WorldTargets(&delivery.Manifest)
	if err != nil {
		return 0, 0, err
	}
	local, err := roots.LocalObjects(ctx, targets)
	if err != nil {
		return 0, 0, err
	}
	plan := worldResourcePlan(delivery, targets, local)
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if !apply {
		b.mu.Lock()
		b.worldKey, b.worldPlan = key, plan.worldPreview
		b.mu.Unlock()
		return plan.localBytes, plan.bytes, nil
	}
	if !approved.permits(plan.worldPreview) {
		b.clearWorld(key)
		return plan.localBytes, plan.bytes, errWorldPreview
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mutation, err := acquireDownloadMutation(target)
	if err != nil {
		return plan.localBytes, plan.bytes, err
	}
	defer mutation.Close()
	reuseBytes, downloadBytes, err = b.applyWorld(ctx, key, approved, roots, remote, delivery, targets, plan, local, progress)
	if err == nil || errors.Is(err, errWorldPreview) {
		b.clearWorld(key)
	}
	return reuseBytes, downloadBytes, err
}

func (b *GameDownloadBackend) applyWorld(ctx context.Context, key worldPreviewKey, approved worldPreview, roots *gameinstall.WorldRoots, remote remoteDownloads, delivery gameDelivery, targets []gameres.Target, plan worldPlan, local map[gameres.Object]bool, progress func(done, total int64)) (int64, int64, error) {
	fail := func(err error) (int64, int64, error) { return plan.localBytes, plan.bytes, err }
	if !b.approvedWorld(key).permits(plan.worldPreview) {
		return fail(errWorldPreview)
	}
	free, err := b.space(roots.TargetPath())
	if err != nil {
		return fail(err)
	}
	const reserve = 64 << 20
	required, err := patchAddBytes(plan.total, plan.localBytes, plan.bytes, reserve)
	if err != nil || free < plan.total+reserve {
		return fail(gameinstall.ErrNoSpace)
	}
	prefs, err := b.preferences(ctx)
	if err != nil {
		return fail(err)
	}
	work, err := roots.Prepare()
	if err != nil {
		return fail(err)
	}
	lease, err := gamedl.Acquire(work)
	if err != nil {
		return fail(err)
	}
	defer lease.Close()
	client := *remote.client
	client.Jar = nil
	engine, err := gamedl.New(gamedl.Options{
		WorkRoot: work, StateRoot: b.StateRoot, DB: b.DB, Client: &client, Resolve: remote.resolve(delivery.Branch), Lease: lease,
		Parameters: gamedl.Parameters{FilesInFlight: defaultFilesInFlight, ConnectionsPerFile: defaultConnectionsPerFile, RateLimitKiB: int64(prefs.RateLimitKiB)},
		UserAgent:  "Oddward/" + b.Version,
	})
	if err != nil {
		return fail(err)
	}
	defer engine.Close()
	// 仅在初算不足时复验缓存。保留完整目标树的空间预算，避免以残缺的分片抵扣。
	if free < required {
		for obj := range plan.objects {
			if engine.VerifyBlob(ctx, obj, nil) == nil {
				required -= obj.Size
			}
		}
		for obj := range local {
			if engine.VerifyBlob(ctx, obj, nil) == nil {
				required -= obj.Size
			}
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if free < required {
			return fail(gameinstall.ErrNoSpace)
		}
	}
	if len(local) != 0 {
		copied, err := roots.CopyLocal(ctx, work, engine, targets, local)
		if err != nil {
			return fail(err)
		}
		plan = worldResourcePlan(delivery, targets, copied)
	}
	if !approved.permits(plan.worldPreview) || !b.approvedWorld(key).permits(plan.worldPreview) {
		return fail(errWorldPreview)
	}
	// 对获准对象固定下载方式。整 Pak 只计费和下载一次。
	task := worldTask(key.target, plan)
	total := plan.bytes + plan.total
	var reportNetwork func(gamedl.Progress)
	var reportStage func(int64, int64)
	if progress != nil {
		progress(0, total)
		var last int64
		reportNetwork = func(sample gamedl.Progress) {
			// 顺序传输完成校验才记入 Downloaded，期间由实际接收字节提供进度。
			// 重试流量可能超过对象大小，下载引擎校验成功后才跨过阶段边界。
			done := min(plan.bytes-1, sample.CachedBytes+max(sample.Downloaded, sample.NetworkBytes))
			if done > last {
				last = done
				progress(done, total)
			}
		}
		reportStage = func(done, _ int64) {
			if done < plan.total {
				progress(plan.bytes+done, total)
			}
		}
	}
	if len(task.Transfers) != 0 {
		if err := engine.Run(ctx, task, reportNetwork); err != nil {
			return fail(err)
		}
	}
	if err := roots.StageAndPublish(ctx, plan.listHash, engine, targets, plan.inputs, reportStage); err != nil {
		return fail(err)
	}
	if progress != nil {
		progress(total, total)
	}
	if len(task.Transfers) != 0 {
		_ = engine.Retire(context.WithoutCancel(ctx), task.ID)
	}
	return plan.localBytes, plan.bytes, nil
}

func worldTask(target string, p worldPlan) gamedl.Task {
	task := gamedl.Task{Purpose: "world-resources", Branch: p.branch, TargetVersion: p.version, ListHash: p.listHash, Kind: gamedl.TaskInstallFiles, State: gamedl.StatePlanning}
	rootID := sha256.Sum256([]byte(target))
	task.InstallKey = fmt.Sprintf("%x", rootID)
	objects := make([]gameres.Object, 0, len(p.objects))
	for object := range p.objects {
		objects = append(objects, object)
	}
	slices.SortFunc(objects, func(a, b gameres.Object) int {
		if a.MD5 < b.MD5 || a.MD5 == b.MD5 && a.Size < b.Size {
			return -1
		}
		if a == b {
			return 0
		}
		return 1
	})
	digest := sha256.New()
	fmt.Fprintln(digest, task.InstallKey, p.branch, p.version, p.listHash)
	for _, object := range objects {
		fmt.Fprintln(digest, object.String())
		task.Transfers = append(task.Transfers, gamedl.Transfer{Object: object, Source: gameres.Source{Kind: gameres.SourceCAS, Object: object, Size: object.Size}})
	}
	task.ID = fmt.Sprintf("%x", digest.Sum(nil))
	return task
}

func (m remoteDownloads) worldDelivery(ctx context.Context) (gameDelivery, error) {
	var failures []error
	for _, root := range m.roots {
		delivery, err := m.worldDeliveryAt(ctx, root)
		if err == nil {
			return delivery, nil
		}
		if ctx.Err() != nil {
			return gameDelivery{}, ctx.Err()
		}
		failures = append(failures, err)
	}
	return gameDelivery{}, errors.Join(failures...)
}

func (m remoteDownloads) worldDeliveryAt(ctx context.Context, root string) (gameDelivery, error) {
	branch := "PC_150"
	seen := make(map[string]bool)
	for len(seen) < 5 && !seen[branch] {
		seen[branch] = true
		config, response, err := m.configAt(ctx, root, branch)
		if err != nil {
			return gameDelivery{}, err
		}
		if next := config.ResConfig; next != nil {
			if next.AppID != gameres.WorldAppID {
				return gameDelivery{}, errDownloadMetadata
			}
			if next.Branch != "" && next.Branch != branch {
				branch = next.Branch
				continue
			}
		}
		url, err := gameres.ManifestURL(root, branch, config.ResVersion)
		if err != nil {
			return gameDelivery{}, err
		}
		archive, err := m.get(ctx, root, url, 32<<20)
		if err != nil {
			return gameDelivery{}, err
		}
		manifest, err := gameres.ParseWorldDelivery(config, archive.Data)
		if err != nil {
			return gameDelivery{}, err
		}
		return gameDelivery{Branch: branch, Config: config, ConfigResponse: response, Manifest: manifest}, nil
	}
	return gameDelivery{}, errDownloadMetadata
}
