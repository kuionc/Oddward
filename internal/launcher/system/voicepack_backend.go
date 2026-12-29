// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameinstall"
	"github.com/nerv-base/Oddward/internal/gamelayout"
	"github.com/nerv-base/Oddward/internal/gamelocate"
	"github.com/nerv-base/Oddward/internal/gameres"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/launchsettings"
	"github.com/nerv-base/Oddward/internal/voicepack"
)

const (
	voicePackTaskPurpose = "voice-pack"
	voiceMinSpaceMargin  = 256 << 20 // 256 MiB 安全余量
)

// VoicePackBackend 实现启动器语音包的对账、官方清单拉取、复用 gamedl 的按需下载、
// 可恢复提交与 GameUserSettings.ini 安全切换。
type VoicePackBackend struct {
	DB        *database.DB
	StateRoot string
	Settings  *launchsettings.Store
	Client    *http.Client
	Version   string

	// 以下为包内合成测试钩子；生产环境均保持零值。
	roots             []string
	settingsPath      string
	prefixResolver    func(root string) string
	processes         func(context.Context) (downloadProcesses, error)
	free              func(string) (int64, error)
	beforeReplace     func(index int) error // 在 Applied=true 落盘后、替换目标文件前触发（不调用回滚，用于模拟硬崩溃）
	afterReplaceCrash int                   // 大于 0 时在替换第 N 个文件后直接返回错误（不调用回滚，用于模拟替换后崩溃）
	failAfterReplace  int                   // 大于 0 时在替换第 N 个文件后模拟故障以验证回滚
	failSettingsWrite func() error
	stampHits         atomic.Int64 // 指纹缓存命中次数（供测试核验）
	stampMisses       atomic.Int64 // 回退完整 MD5 次数（供测试核验）
}

type voiceRecoveryMode uint8

const (
	voiceRecoveryReadOnly voiceRecoveryMode = iota // 只读检测未完成事务，不取锁也不写入
	voiceRecoveryTryLock                           // 存在未完成事务时非阻塞尝试获取双锁后恢复
	voiceRecoveryLocked                            // 调用方已同时持有 mutation 与 work 双锁，直接执行恢复
)

// NewVoicePackBackend 创建生产语音包后端。
func NewVoicePackBackend(db *database.DB, stateRoot string, settings *launchsettings.Store, client *http.Client, version string) *VoicePackBackend {
	return &VoicePackBackend{
		DB:        db,
		StateRoot: stateRoot,
		Settings:  settings,
		Client:    client,
		Version:   version,
	}
}

// SetGamePrefixResolver configures how Linux resolves the Proton prefix used
// for a game root. The resolver is ignored on Windows, which reads
// GameUserSettings.ini from the current user's LOCALAPPDATA.
func (b *VoicePackBackend) SetGamePrefixResolver(resolve func(root string) string) {
	b.prefixResolver = resolve
}

func (b *VoicePackBackend) settingsPathFor(root string) (string, error) {
	prefix := ""
	if b.prefixResolver != nil {
		prefix = b.prefixResolver(root)
	}
	return resolveVoiceSettingsPath(b.settingsPath, root, prefix)
}

func (b *VoicePackBackend) metadata() remoteDownloads {
	roots := b.roots
	if len(roots) == 0 {
		roots = officialDownloadRoots[:]
	}
	client := b.Client
	if client == nil {
		client = http.DefaultClient
	}
	return remoteDownloads{client: client, roots: roots}
}

func (b *VoicePackBackend) observe(ctx context.Context) (downloadProcesses, error) {
	if b.processes != nil {
		return b.processes(ctx)
	}
	return observeDownloadProcesses(ctx)
}

func (b *VoicePackBackend) guard(ctx context.Context, write bool) error {
	p, err := b.observe(ctx)
	if err != nil {
		return errDownloadProcessCheck
	}
	if p.official {
		return errDownloadOfficial
	}
	if p.game && write {
		return voicepack.ErrGameRunning
	}
	return nil
}

func (b *VoicePackBackend) space(path string) (int64, error) {
	if b.free != nil {
		return b.free(path)
	}
	return downloadFree(path)
}

func (b *VoicePackBackend) rateLimitKiB(ctx context.Context) int64 {
	if b.Settings == nil {
		return int64(launchsettings.DefaultDownloads().RateLimitKiB)
	}
	st, err := b.Settings.Load(ctx)
	if err != nil {
		return int64(launchsettings.DefaultDownloads().RateLimitKiB)
	}
	return int64(st.Downloads.RateLimitKiB)
}

func (b *VoicePackBackend) taskRoot(key string) string {
	return filepath.Join(b.StateRoot, "installs", key)
}

func (b *VoicePackBackend) ensureTaskRoot(key string) error {
	installsDir := filepath.Join(b.StateRoot, "installs")
	if err := os.MkdirAll(installsDir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(installsDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(key, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	_, err = downloadDirectory(b.taskRoot(key), false)
	return err
}

type voiceContext struct {
	root         string
	resourceRoot string
	layout       string
	installKey   string
	branch       string
	version      string
	listHash     string
	catalog      voicepack.Catalog
	manifest     gameres.ResList
	deleteList   map[string]bool
	deleteErr    error
	settingsRaw  []byte
	settingsDoc  *voicepack.SettingsDoc
	settingsErr  error
	settingsPth  string
	proc         downloadProcesses
	procErr      error
	recoveryErr  error
}

func (b *VoicePackBackend) inspectLocalInputs(ctx context.Context, root string, recovery voiceRecoveryMode) (voiceContext, error) {
	cleanRoot, err := downloadDirectory(root, false)
	if err != nil {
		return voiceContext{}, err
	}
	key, err := gameinstall.InstallKey(cleanRoot)
	if err != nil {
		return voiceContext{}, err
	}
	layout := gamelayout.Detect(cleanRoot, "")
	resourceRoot := gamelayout.Dir(cleanRoot, layout)
	vc := voiceContext{root: cleanRoot, resourceRoot: resourceRoot, layout: layout, installKey: key}
	vc.proc, vc.procErr = b.observe(ctx)

	switch recovery {
	case voiceRecoveryLocked:
		vc.recoveryErr = b.recoverPendingVoiceTxnsLocked(ctx, cleanRoot, key)
	case voiceRecoveryTryLock:
		vc.recoveryErr = b.tryRecoverPendingVoiceTxns(ctx, cleanRoot, key)
	default:
		vc.recoveryErr = b.pendingVoiceTxnError(ctx, key)
	}
	// 另一加载可能正在恢复设置或替换语音文件，不能把中间状态当成安装结果。
	if vc.recoveryErr != nil {
		return vc, nil
	}

	// 读取 GameUserSettings.ini（只读；缺失或解密失败不影响查看文件状态，但禁止切换）。
	sp, serr := b.settingsPathFor(cleanRoot)
	if serr != nil {
		vc.settingsErr = serr
	} else {
		vc.settingsPth = sp
		raw, doc, rerr := readVoiceSettingsFile(sp)
		if rerr != nil {
			vc.settingsErr = rerr
		} else {
			vc.settingsRaw = raw
			vc.settingsDoc = doc
		}
	}

	// 读取 resconfig.data（失败关闭）。语音目录相对资源根目录
	// （flat 为安装根，官方 fhd/hd 为 fhd/ 或 hd/）。
	topRoot, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return vc, err
	}
	defer topRoot.Close()
	installRoot, err := os.OpenRoot(resourceRoot)
	if err != nil {
		return vc, err
	}
	defer installRoot.Close()

	resCfgBytes, err := readBoundedRegularFile(installRoot, voicepack.ResConfigRelPath, 4<<20)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return vc, voicepack.ErrCatalogMissing
		}
		return vc, voicepack.ErrCatalogMalformed
	}
	cat, err := voicepack.ParseResConfig(resCfgBytes)
	if err != nil {
		return vc, err
	}
	vc.catalog = cat

	// 读取 managerestagdelete.data：不存在为空；存在但不可读/格式异常则失败关闭。
	delBytes, derr := readBoundedRegularFile(installRoot, voicepack.DeleteListRelPath, 2<<20)
	switch {
	case errors.Is(derr, os.ErrNotExist):
		vc.deleteList = nil
	case derr != nil:
		vc.deleteErr = voicepack.ErrDeleteListUnreadable
	default:
		list, perr := voicepack.ParseDeleteList(delBytes)
		if perr != nil {
			vc.deleteErr = perr
		} else {
			vc.deleteList = list
		}
	}

	// 获取当前安装的分支/版本与官方 ResList（优先本地已验证 ResList.xml，否则走官方 HTTPS）。
	branch, version, listHash, manifest, merr := b.resolveManifest(ctx, cleanRoot, topRoot, layout)
	if merr != nil {
		return vc, merr
	}
	vc.branch, vc.version, vc.listHash, vc.manifest = branch, version, listHash, manifest
	return vc, nil
}

func (b *VoicePackBackend) resolveManifest(ctx context.Context, cleanRoot string, topRoot *os.Root, layout string) (branch, version, listHash string, manifest gameres.ResList, err error) {
	if b.DB != nil {
		if store, serr := gameinstall.NewStore(b.DB, filepath.Join(b.StateRoot, "installs")); serr == nil {
			if rec, rerr := store.ReadInstall(cleanRoot); rerr == nil && rec.Branch != "" && rec.Version != "" {
				branch = rec.Branch
				version = rec.Version
				listHash = rec.ListHash
			}
		}
	}
	if branch == "" || version == "" {
		found, ferr := gamelocate.Inspect(ctx, cleanRoot)
		if ferr != nil {
			return "", "", "", gameres.ResList{}, ferr
		}
		branch = found.Branch
		if v, _, verr := gameinstall.ReadOfficialVersions(found); verr == nil && v != "" {
			version = v
		}
	}
	// 优先验证本地官方 config.xml + ResList.xml 是否匹配且完整。
	sdkRel := gamelayout.PatcherSDKRel(layout)
	if cfgBytes, cerr := readBoundedRegularFile(topRoot, sdkRel+"/config.xml", 2<<20); cerr == nil {
		if cfg, perr := gameres.ParseConfig(cfgBytes); perr == nil && cfg.ResVersion != "" && cfg.ListHash != "" {
			if version == "" || cfg.ResVersion == version {
				if resBytes, rerr := readBoundedRegularFile(topRoot, sdkRel+"/ResList.xml", 32<<20); rerr == nil {
					if plain, oerr := gameres.OpenContainer(resBytes); oerr == nil {
						if gameres.VerifyManifestHash(plain, cfg.ListHash) == nil {
							if m, merr := gameres.ParseResList(plain); merr == nil && m.Version == cfg.ResVersion {
								return branch, cfg.ResVersion, cfg.ListHash, m, nil
							}
						}
					}
				}
			}
			if version == "" {
				version = cfg.ResVersion
			}
			if listHash == "" {
				listHash = cfg.ListHash
			}
		}
	}
	if branch == "" {
		return "", "", "", gameres.ResList{}, errDownloadMetadata
	}
	delivery, derr := b.metadata().delivery(ctx, branch, version)
	if derr != nil {
		return "", "", "", gameres.ResList{}, derr
	}
	if listHash != "" && version == delivery.Config.ResVersion && !strings.EqualFold(listHash, delivery.Config.ListHash) {
		return "", "", "", gameres.ResList{}, errDownloadMetadata
	}
	return delivery.Branch, delivery.Config.ResVersion, delivery.Config.ListHash, delivery.Manifest, nil
}

func scanVoiceLocalState(installRoot *os.Root, cat voicepack.Catalog, langFilter voicepack.Language) (voicepack.LocalFileState, error) {
	return scanVoiceLocalStateWithStamps(installRoot, cat, langFilter, nil, nil, nil)
}

func scanVoiceLocalStateWithStamps(
	installRoot voiceScanRoot,
	cat voicepack.Catalog,
	langFilter voicepack.Language,
	stamps map[string]voiceFileStamp,
	hits *atomic.Int64,
	misses *atomic.Int64,
) (out voicepack.LocalFileState, err error) {
	out = voicepack.LocalFileState{Files: map[string]voicepack.LocalFile{}}
	seenKeys := make(map[string]bool)
	for _, lang := range voicepack.AllLanguages() {
		if langFilter != voicepack.LangUnknown && lang != langFilter {
			continue
		}
		lc := cat.Languages[lang]
		for _, r := range lc.Resources {
			for _, p := range r.Files {
				key := strings.ToUpper(p)
				seenKeys[key] = true
				size, digest, exists, hit, newStamp, stampOK, herr := statHashMaybeCached(installRoot, p, stamps)
				if herr != nil {
					return out, herr
				}
				if !exists {
					if stamps != nil {
						delete(stamps, key)
					}
					continue
				}
				if hit {
					if hits != nil {
						hits.Add(1)
					}
				} else if misses != nil {
					misses.Add(1)
				}
				if stamps != nil {
					if stampOK {
						stamps[key] = newStamp
					} else {
						delete(stamps, key)
					}
				}
				out.Files[key] = voicepack.LocalFile{Exists: true, Size: size, MD5: digest}
			}
		}
	}
	if stamps != nil && langFilter == voicepack.LangUnknown {
		for k := range stamps {
			if !seenKeys[k] {
				delete(stamps, k)
			}
		}
	}
	return out, nil
}

func (b *VoicePackBackend) scanVoiceLocalStateCached(
	ctx context.Context,
	installRoot *os.Root,
	installKey string,
	cat voicepack.Catalog,
	langFilter voicepack.Language,
	persistStamps bool,
) (voicepack.LocalFileState, error) {
	stamps := b.loadVoiceStamps(ctx, installKey)
	before := make(map[string]voiceFileStamp, len(stamps))
	for k, v := range stamps {
		before[k] = v
	}
	localState, err := scanVoiceLocalStateWithStamps(installRoot, cat, langFilter, stamps, &b.stampHits, &b.stampMisses)
	if err != nil {
		return localState, err
	}
	if persistStamps && !equalVoiceStampMaps(before, stamps) {
		_ = b.saveVoiceStamps(ctx, installKey, stamps)
	}
	return localState, nil
}

func equalVoiceStampMaps(a, b map[string]voiceFileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		if vb, ok := b[k]; !ok || vb != va {
			return false
		}
	}
	return true
}

func (b *VoicePackBackend) buildSnapshot(ctx context.Context, root string, langFilter voicepack.Language, recovery voiceRecoveryMode) (state.VoicePackSnapshot, voiceContext, map[voicepack.Language]voicepack.LanguagePlan, error) {
	snap := state.VoicePackSnapshot{
		Root:  root,
		Items: state.InitialVoicePackState().Items,
	}
	vc, err := b.inspectLocalInputs(ctx, root, recovery)
	snap.GameRunning = vc.proc.game
	snap.OfficialRunning = vc.proc.official
	if vc.procErr != nil {
		snap.RecoveryError = "无法确认游戏进程状态，请稍后重试。"
	}
	if vc.recoveryErr != nil {
		snap.RecoveryError = vc.recoveryErr.Error()
		for i := range snap.Items {
			snap.Items[i].Status = state.VoiceStatusUnavailable
		}
		return snap, vc, nil, nil
	}
	if vc.settingsErr != nil {
		snap.SettingsWritable = false
		snap.SettingsError = vc.settingsErr.Error()
	} else if vc.settingsDoc != nil {
		snap.CurrentCulture = vc.settingsDoc.CurrentCulture
		snap.SettingsWritable = vc.settingsDoc.CurrentLanguage.Valid()
		if !snap.SettingsWritable {
			snap.SettingsError = "当前 AudioCulture 值无法识别，请在游戏内切换语音。"
		}
	}
	if vc.deleteErr != nil {
		snap.DeleteListError = vc.deleteErr.Error()
	}
	if err != nil {
		snap.CatalogError = err.Error()
		for i := range snap.Items {
			snap.Items[i].Status = state.VoiceStatusUnavailable
		}
		return snap, vc, nil, err
	}

	installRoot, oerr := os.OpenRoot(vc.resourceRoot)
	if oerr != nil {
		snap.CatalogError = oerr.Error()
		return snap, vc, nil, oerr
	}
	defer installRoot.Close()

	persistStamps := recovery != voiceRecoveryReadOnly
	localState, serr := b.scanVoiceLocalStateCached(ctx, installRoot, vc.installKey, vc.catalog, langFilter, persistStamps)
	if serr != nil {
		snap.CatalogError = serr.Error()
		return snap, vc, nil, serr
	}

	plans := make(map[voicepack.Language]voicepack.LanguagePlan, 4)
	for i, lang := range voicepack.AllLanguages() {
		item := state.VoicePackItem{
			Language: lang.Code(),
			Name:     lang.Name(),
		}
		if langFilter != voicepack.LangUnknown && lang != langFilter {
			snap.Items[i] = item
			continue
		}
		plan, perr := voicepack.BuildPlan(vc.catalog, vc.manifest, lang, vc.deleteList, localState)
		if perr != nil {
			item.Status = state.VoiceStatusUnavailable
			item.Note = perr.Error()
			snap.Items[i] = item
			continue
		}
		plans[lang] = plan
		item.TotalBytes = plan.TotalBytes
		item.InstalledBytes = plan.InstalledBytes
		item.DownloadBytes = plan.DownloadBytes
		item.MissingFiles = plan.MissingCount
		item.CorruptFiles = plan.CorruptCount + plan.OutdatedCount
		item.ExcludedFiles = plan.ExcludedCount
		item.BlockedByDeleteList = plan.BlockedByDeleteList
		item.Active = vc.settingsDoc != nil && vc.settingsDoc.CurrentLanguage == lang

		switch {
		case plan.BlockedByDeleteList:
			item.Status = state.VoiceStatusUnavailable
			item.Note = "已被游戏标记为删除，请先在游戏内资源管理恢复。"
		case plan.Complete():
			if item.Active {
				item.Status = state.VoiceStatusActive
			} else {
				item.Status = state.VoiceStatusInstalled
			}
		case plan.InstalledCount == 0 && plan.CorruptCount == 0 && plan.OutdatedCount == 0:
			item.Status = state.VoiceStatusNotInstalled
		default:
			item.Status = state.VoiceStatusNeedsUpdate
		}

		// 安装索引仅作缓存，实际状态以本次对账为准。
		dbState := "missing"
		switch {
		case plan.Complete():
			dbState = "installed"
		case plan.CorruptCount > 0:
			dbState = "corrupt"
		case plan.InstalledCount > 0 || plan.OutdatedCount > 0:
			dbState = "outdated"
		}
		_ = b.saveVoiceInstall(ctx, voiceInstallRow{
			InstallKey:    vc.installKey,
			Language:      lang.Code(),
			Branch:        vc.branch,
			Version:       vc.version,
			ListHash:      vc.listHash,
			CatalogDigest: vc.catalog.Digest,
			State:         dbState,
			FilesJSON:     encodeDBInstalledFiles(plan.Files),
			TotalBytes:    plan.TotalBytes,
		})
		snap.Items[i] = item
	}
	return snap, vc, plans, nil
}

// Load 对账并返回当前安装的语音包状态快照。
// 若存在未完成事务，仅在成功非阻塞获取双锁后执行恢复；否则只报告待恢复状态，绝不无锁写入。
func (b *VoicePackBackend) Load(ctx context.Context, root string) (state.VoicePackSnapshot, error) {
	if err := ensureVoiceDB(b.DB); err != nil {
		return state.VoicePackSnapshot{Root: root, CatalogError: err.Error()}, err
	}
	snap, _, _, err := b.buildSnapshot(ctx, root, voicepack.LangUnknown, voiceRecoveryTryLock)
	return snap, err
}

func voicePackTaskID(installKey, langCode, listHash string) string {
	sum := sha256.Sum256([]byte(installKey + "|" + langCode + "|" + listHash))
	return "vp-" + hex.EncodeToString(sum[:8])
}

// Download 复用 gamedl 下载并校验目标语言缺失/损坏/过期的文件，随后在游戏关闭且无冲突锁时执行可恢复提交，
// 若 switchAfter 为真且设置文件可写，提交后继续安全切换 AudioCulture。
func (b *VoicePackBackend) Download(ctx context.Context, root, langCode string, switchAfter bool, report func(launcher.VoicePackProgress)) (state.VoicePackSnapshot, error) {
	if err := ensureVoiceDB(b.DB); err != nil {
		return state.VoicePackSnapshot{Root: root, CatalogError: err.Error()}, err
	}
	if report == nil {
		report = func(launcher.VoicePackProgress) {}
	}
	lang, ok := voicepack.ParseLanguage(langCode)
	if !ok {
		return state.VoicePackSnapshot{Root: root}, voicepack.ErrUnsupportedLanguage
	}
	cleanRoot, err := downloadDirectory(root, false)
	if err != nil {
		return state.VoicePackSnapshot{Root: root}, err
	}
	if err := b.guard(ctx, true); err != nil {
		snap, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
		return snap, err
	}
	// 下载前在双锁下尝试恢复未完成事务；拿不到锁或游戏仍在运行时直接停止，绝不继续下载。
	if key, kerr := gameinstall.InstallKey(cleanRoot); kerr == nil {
		if rerr := b.tryRecoverPendingVoiceTxns(ctx, cleanRoot, key); rerr != nil {
			snap, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
			return snap, rerr
		}
	}
	snap, vc, plans, err := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
	if err != nil {
		return snap, err
	}
	if vc.recoveryErr != nil {
		return snap, vc.recoveryErr
	}
	if vc.deleteErr != nil {
		return snap, vc.deleteErr
	}
	plan, ok := plans[lang]
	if !ok {
		return snap, voicepack.ErrManifestIncomplete
	}
	if plan.BlockedByDeleteList {
		return snap, voicepack.ErrDeleteListBlocked
	}
	if switchAfter && !snap.SettingsWritable {
		if vc.settingsErr != nil {
			return snap, vc.settingsErr
		}
		return snap, voicepack.ErrSettingsFormat
	}

	need := plan.NeedDownloadFiles()
	if len(need) > 0 {
		// 空间预检（防溢出保守估算：缓存新 blob + 安装副本 + 备份旧文件 + 最大单文件缓冲 + 安全余量）。
		free, ferr := b.space(vc.root)
		if ferr != nil {
			return snap, ferr
		}
		if plan.PeakBytes > math.MaxInt64-voiceMinSpaceMargin {
			return snap, gameinstall.ErrNoSpace
		}
		if free < plan.PeakBytes+voiceMinSpaceMargin {
			return snap, gameinstall.ErrNoSpace
		}

		// 准备下载工作目录并复用 gamedl.Engine 缓存与断点续传。
		lease, lerr := acquireDownloadWork(vc.root)
		if lerr != nil {
			return snap, lerr
		}
		if err := b.ensureTaskRoot(vc.installKey); err != nil {
			_ = lease.Close()
			return snap, err
		}
		meta := b.metadata()
		engine, eerr := gamedl.New(gamedl.Options{
			DB:        b.DB,
			WorkRoot:  downloadWork(vc.root),
			StateRoot: b.taskRoot(vc.installKey),
			Client:    meta.client,
			Resolve:   meta.resolve(vc.branch),
			Lease:     lease,
			Parameters: gamedl.Parameters{
				FilesInFlight:      defaultFilesInFlight,
				ConnectionsPerFile: defaultConnectionsPerFile,
				RateLimitKiB:       b.rateLimitKiB(ctx),
			},
			UserAgent: "Oddward/" + b.Version,
		})
		if eerr != nil {
			_ = lease.Close()
			return snap, eerr
		}

		taskID := voicePackTaskID(vc.installKey, lang.Code(), vc.listHash)
		seen := map[gameres.Object]bool{}
		task := gamedl.Task{
			ID:            taskID,
			InstallKey:    vc.installKey,
			Purpose:       voicePackTaskPurpose,
			Branch:        vc.branch,
			TargetVersion: vc.version,
			ListHash:      vc.listHash,
			Kind:          gamedl.TaskUpdateFiles,
			State:         gamedl.StatePlanning,
		}
		for _, spec := range need {
			obj := gameres.Object{MD5: spec.MD5, Size: spec.Size}
			task.Targets = append(task.Targets, gamedl.InstallTarget{
				Path:   spec.Path,
				Object: obj,
				Action: gameres.ActionFull,
				State:  gamedl.TargetPending,
			})
			if seen[obj] {
				continue
			}
			seen[obj] = true
			src := spec.Source
			var blocks []gameres.Block
			switch src.Kind {
			case gameres.SourceCAS:
				if src.Object != obj || src.Offset != 0 || (src.Size != 0 && src.Size != obj.Size) {
					_ = engine.Close()
					_ = lease.Close()
					return snap, voicepack.ErrManifestIncomplete
				}
				if src.Size == 0 {
					src.Size = obj.Size
				}
				blocks = spec.Blocks
			case gameres.SourcePakRange:
				// Package/Entry 必须走容器 Pak 的字节范围下载，并置空 Blocks。
				if src.Size != obj.Size || src.Offset < 0 || src.Offset > src.Object.Size-src.Size {
					_ = engine.Close()
					_ = lease.Close()
					return snap, voicepack.ErrManifestIncomplete
				}
				blocks = nil
			default:
				_ = engine.Close()
				_ = lease.Close()
				return snap, voicepack.ErrManifestIncomplete
			}
			task.Transfers = append(task.Transfers, gamedl.Transfer{
				Object: obj,
				Source: src,
				Blocks: blocks,
			})
		}

		// 若历史任务存在但待下载集合已变化（例如部分文件已被修复），先退役旧任务但保留已验缓存 blob。
		if existing, loadErr := engine.Store().Load(ctx, taskID); loadErr == nil {
			if !sameVoiceTask(existing, task) || existing.State == gamedl.StateStale {
				_ = engine.Retire(ctx, taskID)
			}
		}

		report(launcher.VoicePackProgress{
			Language: lang.Code(),
			Phase:    state.VoicePhaseDownloading,
			Total:    plan.DownloadBytes,
		})
		stopRate := make(chan struct{})
		rateDone := make(chan struct{})
		go func() {
			defer close(rateDone)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			last := b.rateLimitKiB(ctx)
			for {
				select {
				case <-stopRate:
					return
				case <-ticker.C:
					if rate := b.rateLimitKiB(ctx); rate != last {
						if engine.SetRateLimitKiB(rate) == nil {
							last = rate
						}
					}
				}
			}
		}()
		runErr := engine.Run(ctx, task, func(pr gamedl.Progress) {
			if pr.Stage != "downloading" && pr.Stage != "restarting" {
				return
			}
			rate := int64(0)
			if pr.BytesPerSecond > 0 && pr.BytesPerSecond < math.MaxInt64 {
				rate = int64(pr.BytesPerSecond)
			}
			eta := int32(0)
			if pr.ETAKnown && pr.ETA > 0 {
				eta = int32(min(pr.ETA/time.Second, math.MaxInt32))
			}
			report(launcher.VoicePackProgress{
				Language:   lang.Code(),
				Phase:      state.VoicePhaseDownloading,
				Downloaded: pr.Downloaded + pr.CachedBytes,
				Total:      pr.Total + pr.CachedBytes,
				Rate:       rate,
				ETASecs:    eta,
			})
		})
		close(stopRate)
		<-rateDone
		if runErr != nil {
			_ = engine.Close()
			_ = lease.Close()
			after, _, _, _ := b.buildSnapshot(context.WithoutCancel(ctx), vc.root, voicepack.LangUnknown, voiceRecoveryReadOnly)
			return after, runErr
		}

		report(launcher.VoicePackProgress{
			Language: lang.Code(),
			Phase:    state.VoicePhaseVerifying,
			Total:    plan.TotalBytes,
		})

		// 逐文件验证已下载的 blob 并获取绝对路径（随后释放 lease 改为获取 mutation+lease 提交）。
		blobPaths := make(map[string]string, len(need))
		workAbs := downloadWork(vc.root)
		for _, spec := range need {
			obj := gameres.Object{MD5: spec.MD5, Size: spec.Size}
			relBlob, berr := engine.BlobSource(ctx, obj)
			if berr != nil {
				_ = engine.Close()
				_ = lease.Close()
				after, _, _, _ := b.buildSnapshot(context.WithoutCancel(ctx), vc.root, voicepack.LangUnknown, voiceRecoveryReadOnly)
				return after, berr
			}
			blobPaths[spec.Path] = filepath.Join(workAbs, filepath.FromSlash(relBlob))
		}
		_ = engine.Close()
		_ = lease.Close()

		// 提交阶段获取与游戏更新/启动相同的跨进程互斥锁 + 工作目录锁。
		report(launcher.VoicePackProgress{
			Language: lang.Code(),
			Phase:    state.VoicePhaseCommitting,
			Total:    plan.TotalBytes,
		})
		if err := b.commitVoiceFiles(ctx, vc, lang, plan, blobPaths, taskID); err != nil {
			after, _, _, _ := b.buildSnapshot(context.WithoutCancel(ctx), vc.root, voicepack.LangUnknown, voiceRecoveryReadOnly)
			return after, err
		}
	}

	if switchAfter {
		report(launcher.VoicePackProgress{
			Language: lang.Code(),
			Phase:    state.VoicePhaseSwitching,
		})
		return b.Switch(ctx, vc.root, lang.Code())
	}
	after, _, _, err := b.buildSnapshot(ctx, vc.root, voicepack.LangUnknown, voiceRecoveryReadOnly)
	return after, err
}

func (b *VoicePackBackend) commitVoiceFiles(
	ctx context.Context,
	vc voiceContext,
	lang voicepack.Language,
	plan voicepack.LanguagePlan,
	blobPaths map[string]string,
	taskID string,
) error {
	if err := b.guard(ctx, true); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exclusion, err := acquireDownloadMutation(vc.root)
	if err != nil {
		return err
	}
	defer exclusion.Close()

	lease, err := acquireDownloadWork(vc.root)
	if err != nil {
		return err
	}
	defer lease.Close()

	if err := b.recoverPendingVoiceTxnsLocked(ctx, vc.root, vc.installKey); err != nil {
		return err
	}
	if err := b.guard(ctx, true); err != nil {
		return err
	}

	// 提交前再次检查 managerestagdelete.data。
	installRoot, err := os.OpenRoot(vc.resourceRoot)
	if err != nil {
		return err
	}
	defer installRoot.Close()
	if delBytes, derr := readBoundedRegularFile(installRoot, voicepack.DeleteListRelPath, 2<<20); derr == nil {
		list, perr := voicepack.ParseDeleteList(delBytes)
		if perr != nil {
			return perr
		}
		for _, f := range plan.Files {
			if list[strings.ToUpper(f.Path)] {
				return voicepack.ErrDeleteListBlocked
			}
		}
	} else if !errors.Is(derr, os.ErrNotExist) {
		return voicepack.ErrDeleteListUnreadable
	}

	txnID := newVoiceTxnID()
	backupDir := filepath.Join(downloadWork(vc.root), "voicepack-backups", txnID)
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return err
	}
	need := plan.NeedDownloadFiles()
	entries := make([]voiceTxnEntry, 0, len(need))
	for _, spec := range need {
		if err := validateVoiceInstallRelPath(spec.Path); err != nil {
			return err
		}
		entries = append(entries, voiceTxnEntry{
			Path:       spec.Path,
			TargetMD5:  spec.MD5,
			TargetSize: spec.Size,
		})
	}
	if !gamelayout.ValidDir(vc.layout) {
		return voicepack.ErrPathUnsafe
	}
	rec := voiceTxnRecord{
		TxnID:      txnID,
		InstallKey: vc.installKey,
		Kind:       "commit",
		Language:   lang.Code(),
		Layout:     vc.layout,
		Phase:      voiceTxnPreparing,
		BackupDir:  backupDir,
		Entries:    entries,
	}
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return err
	}

	rollback := func(cause error) error {
		rec.Phase = voiceTxnRollingBack
		rec.Err = cause.Error()
		_ = b.saveVoiceTxn(context.WithoutCancel(ctx), rec)
		if rerr := rollbackCommitTxn(vc.root, rec); rerr != nil {
			rec.Phase = voiceTxnFailed
			rec.Err = fmt.Sprintf("%v；回滚失败：%v", cause, rerr)
			_ = b.saveVoiceTxn(context.WithoutCancel(ctx), rec)
			return fmt.Errorf("%w: %s", voicepack.ErrRecoveryRequired, rec.Err)
		}
		rec.Phase = voiceTxnRolledBack
		_ = b.saveVoiceTxn(context.WithoutCancel(ctx), rec)
		_ = os.RemoveAll(backupDir)
		return cause
	}

	rec.Phase = voiceTxnApplying
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return err
	}

	replaced := 0
	for i := range rec.Entries {
		e := &rec.Entries[i]
		blobPath := blobPaths[e.Path]
		if blobPath == "" {
			return rollback(errors.New("缺少已校验的语音包缓存文件"))
		}
		if err := ensureParentDirsSafe(installRoot, e.Path); err != nil {
			return rollback(err)
		}
		curSize, curMD5, exists, serr := statAndHashRel(installRoot, e.Path)
		if serr != nil {
			return rollback(serr)
		}
		if exists {
			e.Existed = true
			e.PrevSize = curSize
			e.PrevMD5 = curMD5
			e.BackupName = fmt.Sprintf("%04d.bak", i)
			srcFull := filepath.Join(vc.resourceRoot, filepath.FromSlash(e.Path))
			bakFull := filepath.Join(backupDir, e.BackupName)
			if err := copyFileWithVerify(srcFull, bakFull, curSize, curMD5); err != nil {
				return rollback(err)
			}
			// 备份完成后先持久化记录，确保中途崩溃能找到备份。
			if err := b.saveVoiceTxn(ctx, rec); err != nil {
				return rollback(err)
			}
		}
		// 替换目标文件前先把该条目标记为 Applied=true 并持久化，消除“文件已替换但未记账”的崩溃窗口。
		e.Applied = true
		if err := b.saveVoiceTxn(ctx, rec); err != nil {
			return rollback(err)
		}
		if b.beforeReplace != nil {
			if err := b.beforeReplace(i); err != nil {
				return err
			}
		}
		destFull := filepath.Join(vc.resourceRoot, filepath.FromSlash(e.Path))
		if err := copyBlobAtomicToInstall(blobPath, destFull, e.TargetSize, e.TargetMD5); err != nil {
			return rollback(err)
		}
		replaced++
		if b.afterReplaceCrash > 0 && replaced == b.afterReplaceCrash {
			return errors.New("模拟替换后状态保存前崩溃")
		}
		if b.failAfterReplace > 0 && replaced == b.failAfterReplace {
			return rollback(errors.New("模拟中途写入失败"))
		}
	}

	// 提交后全量复核目标语言所有文件（始终执行完整 MD5，不信任指纹缓存），并同步刷新已校验指纹。
	rec.Phase = voiceTxnVerifying
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return rollback(err)
	}
	verifiedStamps := make(map[string]voiceFileStamp, len(plan.Files))
	for _, f := range plan.Files {
		sz, digest, exists, _, st, stOK, serr := statHashMaybeCached(installRoot, f.Path, nil)
		if serr != nil || !exists || sz != f.Size || !strings.EqualFold(digest, f.MD5) {
			return rollback(voicepack.ErrIncompleteFiles)
		}
		if stOK {
			verifiedStamps[strings.ToUpper(f.Path)] = st
		}
	}

	rec.Phase = voiceTxnDone
	rec.Err = ""
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return err
	}
	_ = os.RemoveAll(backupDir)
	if len(verifiedStamps) > 0 {
		merged := b.loadVoiceStamps(ctx, vc.installKey)
		for k, st := range verifiedStamps {
			merged[k] = st
		}
		_ = b.saveVoiceStamps(ctx, vc.installKey, merged)
	}

	// 退役本次任务并安全回收不再被引用的缓存 blob（保留其他任务仍在使用的 blob）。
	if taskID != "" {
		meta := b.metadata()
		if eng, eerr := gamedl.New(gamedl.Options{
			DB:        b.DB,
			WorkRoot:  downloadWork(vc.root),
			StateRoot: b.taskRoot(vc.installKey),
			Client:    meta.client,
			Resolve:   meta.resolve(vc.branch),
			Lease:     lease,
			UserAgent: "Oddward/" + b.Version,
		}); eerr == nil {
			_ = eng.Retire(ctx, taskID)
			_ = eng.Close()
		}
		_, _ = gamedl.Collect(ctx, gamedl.GCOptions{
			DB:           b.DB,
			WorkRoot:     downloadWork(vc.root),
			StateRoot:    b.taskRoot(vc.installKey),
			Lease:        lease,
			MaxBlobBytes: 1,
		})
	}
	return nil
}

// Switch 在游戏关闭且目标语言文件全部校验通过后，安全修改 GameUserSettings.ini 的 AudioCulture。
func (b *VoicePackBackend) Switch(ctx context.Context, root, langCode string) (state.VoicePackSnapshot, error) {
	if err := ensureVoiceDB(b.DB); err != nil {
		return state.VoicePackSnapshot{Root: root, CatalogError: err.Error()}, err
	}
	lang, ok := voicepack.ParseLanguage(langCode)
	if !ok {
		return state.VoicePackSnapshot{Root: root}, voicepack.ErrUnsupportedLanguage
	}
	cleanRoot, err := downloadDirectory(root, false)
	if err != nil {
		return state.VoicePackSnapshot{Root: root}, err
	}
	if err := b.guard(ctx, true); err != nil {
		snap, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
		return snap, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exclusion, err := acquireDownloadMutation(cleanRoot)
	if err != nil {
		snap, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
		return snap, err
	}
	defer exclusion.Close()

	lease, err := acquireDownloadWork(cleanRoot)
	if err != nil {
		snap, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
		return snap, err
	}
	defer lease.Close()

	snap, vc, plans, err := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryLocked)
	if err != nil {
		return snap, err
	}
	if vc.recoveryErr != nil {
		return snap, vc.recoveryErr
	}
	if vc.deleteErr != nil {
		return snap, vc.deleteErr
	}
	if vc.settingsErr != nil || vc.settingsDoc == nil || !snap.SettingsWritable {
		if vc.settingsErr != nil {
			return snap, vc.settingsErr
		}
		return snap, voicepack.ErrSettingsFormat
	}
	plan, ok := plans[lang]
	if !ok {
		return snap, voicepack.ErrManifestIncomplete
	}
	if plan.BlockedByDeleteList {
		return snap, voicepack.ErrDeleteListBlocked
	}
	if !plan.Complete() {
		return snap, voicepack.ErrIncompleteFiles
	}

	// 写入前最后一次确认游戏未运行。
	if err := b.guard(ctx, true); err != nil {
		return snap, err
	}

	txnID := newVoiceTxnID()
	backupDir := filepath.Join(b.StateRoot, "voicepack-backups", txnID)
	backupPath, err := backupSettingsBytes(backupDir, vc.settingsRaw)
	if err != nil {
		return snap, err
	}
	rec := voiceTxnRecord{
		TxnID:        txnID,
		InstallKey:   vc.installKey,
		Kind:         "switch",
		Language:     lang.Code(),
		Layout:       vc.layout,
		Phase:        voiceTxnApplying,
		BackupDir:    backupDir,
		SettingsPath: vc.settingsPth,
	}
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return snap, err
	}
	if err := writeGameUserSettingsSafe(ctx, vc.settingsPth, backupPath, vc.settingsRaw, vc.settingsDoc, lang, b.failSettingsWrite); err != nil {
		rec.Phase = voiceTxnRolledBack
		rec.Err = err.Error()
		_ = b.saveVoiceTxn(context.WithoutCancel(ctx), rec)
		after, _, _, _ := b.buildSnapshot(context.WithoutCancel(ctx), cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
		return after, err
	}
	rec.Phase = voiceTxnDone
	rec.Err = ""
	if err := b.saveVoiceTxn(ctx, rec); err != nil {
		return snap, err
	}
	_ = pruneVoiceSettingsBackups(filepath.Join(b.StateRoot, "voicepack-backups"), 3)
	after, _, _, _ := b.buildSnapshot(ctx, cleanRoot, voicepack.LangUnknown, voiceRecoveryReadOnly)
	return after, nil
}

func sameVoiceTask(a, b gamedl.Task) bool {
	if a.ListHash != b.ListHash || a.Branch != b.Branch || a.TargetVersion != b.TargetVersion || a.InstallKey != b.InstallKey || len(a.Transfers) != len(b.Transfers) {
		return false
	}
	for i := range a.Transfers {
		if a.Transfers[i].Object != b.Transfers[i].Object || a.Transfers[i].Source != b.Transfers[i].Source {
			return false
		}
	}
	return true
}
