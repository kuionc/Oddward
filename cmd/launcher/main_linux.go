// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

// Launcher Linux entry point. It wires the MyGo main window to the Proton
// helper-backed native CN login session.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/Oddward/internal/buildinfo"
	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/cnlogin/broker"
	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
	loginuinative "github.com/nerv-base/Oddward/internal/cnlogin/loginui/native"
	"github.com/nerv-base/Oddward/internal/cnlogin/passwordui"
	"github.com/nerv-base/Oddward/internal/cnlogin/runner"
	"github.com/nerv-base/Oddward/internal/cnlogin/session"
	"github.com/nerv-base/Oddward/internal/database"
	"github.com/nerv-base/Oddward/internal/launcher"
	"github.com/nerv-base/Oddward/internal/launcher/state"
	"github.com/nerv-base/Oddward/internal/uitext"
)

type envList []string

func (e *envList) String() string { return strings.Join(*e, ",") }
func (e *envList) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("environment entry must be KEY=VALUE")
	}
	*e = append(*e, v)
	return nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, " ") }
func (s *stringList) Set(v string) error {
	if v == "" {
		return errors.New("argument must not be empty")
	}
	*s = append(*s, v)
	return nil
}

type linuxLaunchConfig struct {
	gameRoot       string
	proton         string
	prefix         string
	windowsRoot    string
	helper         string
	protonEnv      []string
	wrapper        string
	wrapperArgs    []string
	loginUI        string
	accountBackend string
}

type linuxStore struct {
	mu   sync.Mutex
	pref launcher.ManagedPreferences
}

func (s *linuxStore) Load(context.Context) (launcher.ManagedPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pref, nil
}

func (s *linuxStore) Save(_ context.Context, p launcher.ManagedPreferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pref = p
	return nil
}

// linuxAccountStore is the common surface of the persistent accounts.Store and
// the process-lifetime memory fallback.
type linuxAccountStore interface {
	session.Accounts
	ListBasic(context.Context) ([]accounts.Account, string, error)
}

type linuxManagedBackend struct {
	cfg      linuxLaunchConfig
	accounts linuxAccountStore
	opener   string
}

func (b *linuxManagedBackend) Locate(ctx context.Context, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("请选择游戏安装目录")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errors.New("游戏目录无效")
	}
	if _, err := launch.InspectLocal(ctx, abs); err != nil {
		return "", linuxPrepareError(err)
	}
	return abs, nil
}

func (b *linuxManagedBackend) Prepare(ctx context.Context, root string, progress func(launcher.ManagedTransfer)) (launcher.GamePlan, error) {
	if progress != nil {
		progress(launcher.ManagedTransfer{Stage: "checking"})
	}
	if strings.TrimSpace(b.cfg.helper) == "" {
		return nil, errors.New("缺少 cnhelper.exe 路径（使用 --helper 指定）")
	}
	info, err := os.Stat(b.cfg.helper)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("找不到 cnhelper.exe，请检查 --helper 路径")
	}
	if strings.TrimSpace(b.cfg.proton) == "" {
		return nil, errors.New("未找到 Proton，请用 --proton 指定 proton 入口")
	}
	if strings.TrimSpace(b.cfg.prefix) == "" {
		return nil, errors.New("缺少 Proton 前缀路径（使用 --prefix 指定）")
	}
	login := b.opener
	if login == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, errors.New("无法定位启动器可执行文件")
		}
		login = exe
	}
	if progress != nil {
		progress(launcher.ManagedTransfer{Stage: "preparing"})
	}
	plan, err := session.Prepare(ctx, session.Config{
		Root:            root,
		LoginUI:         login,
		LoginUIArgs:     []string{loginui.Mode},
		Accounts:        b.accounts,
		HTTPClient:      &http.Client{},
		LauncherVersion: buildinfo.Version,
		OpenURL:         openExternal,
		Proton: &session.ProtonConfig{
			Path:        b.cfg.proton,
			CompatData:  b.cfg.prefix,
			HelperPath:  b.cfg.helper,
			WindowsRoot: b.cfg.windowsRoot,
			Env:         b.cfg.protonEnv,
			Wrapper:     wrapperPrefix(b.cfg.wrapper, b.cfg.wrapperArgs),
		},
	})
	if err != nil {
		return nil, linuxPrepareError(err)
	}
	if progress != nil {
		progress(launcher.ManagedTransfer{Stage: "ready"})
	}
	return linuxGamePlan{plan: plan}, nil
}

type linuxGamePlan struct{ plan *session.Plan }

func (p linuxGamePlan) Summary() string { return p.plan.Summary() }
func (p linuxGamePlan) Close() error    { return p.plan.Close() }
func (p linuxGamePlan) Start(ctx context.Context) (launcher.GameSession, error) {
	started, err := p.plan.Start(ctx)
	if err != nil {
		return nil, linuxPrepareError(err)
	}
	if started == nil {
		return nil, launcher.ErrGameUnobserved
	}
	return linuxGameSession{session: started}, nil
}

type linuxGameSession struct{ session *session.Session }

func (s linuxGameSession) SendCode(context.Context, string) error { return errLinuxNativeLogin }
func (s linuxGameSession) LoginPhone(context.Context, string, string, bool) error {
	return errLinuxNativeLogin
}
func (s linuxGameSession) LoginSaved(context.Context, string) error { return errLinuxNativeLogin }
func (s linuxGameSession) Forget(context.Context, string) error     { return errLinuxNativeLogin }
func (s linuxGameSession) Notices() <-chan launcher.GameNotice      { return nil }
func (s linuxGameSession) Wait(ctx context.Context) error {
	code, err := s.session.Wait(ctx)
	if err != nil {
		return err
	}
	if code != 0 {
		return &launcher.GameExitError{Code: code}
	}
	return nil
}
func (s linuxGameSession) Close() error { return s.session.Close() }

var errLinuxNativeLogin = errors.New("登录由原生登录窗口处理")

func linuxPrepareError(err error) error {
	switch {
	case errors.Is(err, broker.ErrUnobserved):
		return launcher.ErrGameUnobserved
	case errors.Is(err, launch.ErrFilesMissing):
		return errors.New("游戏文件不完整，请先确认选择的是含 fhd 与 NTELauncher 的游戏根目录")
	case errors.Is(err, launch.ErrUnsupportedSDK):
		return errors.New("当前游戏版本暂不支持原生登录，请使用官方启动器")
	case errors.Is(err, runner.ErrProton):
		return errors.New("Proton 不可用，请检查 --proton 路径")
	case errors.Is(err, runner.ErrInvalidConfig), errors.Is(err, runner.ErrInvalidPath):
		return errors.New("Proton 启动配置无效，请检查 --proton、--prefix 与 --helper")
	default:
		return err
	}
}

func openExternal(raw string) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return
	}
	if err := mygo.Shell.OpenExternal(parsed.String()); err != nil {
		log.Print("open external url failed")
	}
}

func wrapperPrefix(wrapper string, args []string) []string {
	wrapper = strings.TrimSpace(wrapper)
	if wrapper == "" {
		return nil
	}
	out := make([]string, 0, 1+len(args))
	out = append(out, wrapper)
	out = append(out, args...)
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func openLinuxAccounts(ctx context.Context, dataDir string, protector accounts.KeyProtector) (*accounts.Store, func(), error) {
	db, err := database.Open(ctx, database.Options{Path: filepath.Join(dataDir, database.FileName)})
	if err != nil {
		return nil, nil, err
	}
	store, err := accounts.Open(db, filepath.Join(dataDir, "accounts"), protector)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	if err := store.ImportLegacy(ctx); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return store, func() { _ = db.Close() }, nil
}

func passwordPromptFor(executable string) accounts.PasswordPrompt {
	if strings.TrimSpace(executable) == "" {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		return passwordui.Request(ctx, executable, "请输入 Bitwarden 主密码以解锁 Oddward 账户密钥。\n密码只用于本机解锁，不会写入磁盘。")
	}
}

func main() {
	if handled, code := passwordui.Run(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := loginuinative.Run(os.Args[1:]); handled {
		os.Exit(code)
	}
	log.SetFlags(log.Ltime | log.Lmicroseconds)

	var cfg linuxLaunchConfig
	var extraEnv envList
	var wrapperArgs stringList
	flag.StringVar(&cfg.gameRoot, "game-root", os.Getenv("ODDWARD_GAME_ROOT"), "local game root (contains fhd and NTELauncher)")
	flag.StringVar(&cfg.proton, "proton", os.Getenv("ODDWARD_PROTON"), "absolute path to the Proton entry point")
	flag.StringVar(&cfg.prefix, "prefix", firstNonEmpty(os.Getenv("ODDWARD_PREFIX"), os.Getenv("STEAM_COMPAT_DATA_PATH")), "STEAM_COMPAT_DATA_PATH (Proton prefix root)")
	flag.StringVar(&cfg.windowsRoot, "windows-root", os.Getenv("ODDWARD_WINDOWS_ROOT"), "game root inside the prefix, e.g. C:\\Neverness To Everness")
	flag.StringVar(&cfg.helper, "helper", os.Getenv("ODDWARD_HELPER"), "absolute path to cnhelper.exe")
	flag.StringVar(&cfg.loginUI, "login-ui", os.Getenv("ODDWARD_LOGIN_UI"), "login window helper executable (defaults to this executable)")
	flag.StringVar(&cfg.accountBackend, "account-backend", os.Getenv("ODDWARD_ACCOUNT_BACKEND"), "account key backend: auto, secret-service, bitwarden or memory (default auto)")
	flag.Var(&extraEnv, "proton-env", "additional KEY=VALUE environment for the Proton helper (repeatable)")
	flag.StringVar(&cfg.wrapper, "wrapper", firstNonEmpty(os.Getenv("ODDWARD_WRAPPER")), "optional wrapper executable before Proton, e.g. gamescope or mangohud")
	flag.Var(&wrapperArgs, "wrapper-arg", "one argument token for the wrapper executable (repeatable)")
	flag.Parse()
	cfg.protonEnv = extraEnv
	cfg.wrapperArgs = wrapperArgs

	if cfg.gameRoot != "" {
		if abs, err := filepath.Abs(cfg.gameRoot); err == nil {
			cfg.gameRoot = abs
		}
	}
	if cfg.proton == "" {
		found, err := runner.DiscoverProton()
		if err == nil {
			cfg.proton = found
		} else {
			log.Printf("Proton not found automatically: %v", err)
		}
	}
	if cfg.proton != "" {
		if abs, err := filepath.Abs(cfg.proton); err == nil {
			cfg.proton = abs
		}
	}
	if cfg.prefix == "" {
		if dataHome, err := os.UserHomeDir(); err == nil {
			cfg.prefix = filepath.Join(dataHome, ".local", "share", "oddward", "proton")
		}
	}
	if cfg.prefix != "" {
		if abs, err := filepath.Abs(cfg.prefix); err == nil {
			cfg.prefix = abs
		}
	}
	exe, _ := os.Executable()
	if cfg.helper == "" && exe != "" {
		cfg.helper = filepath.Join(filepath.Dir(exe), "cnhelper.exe")
	}
	if cfg.helper != "" {
		if abs, err := filepath.Abs(cfg.helper); err == nil {
			cfg.helper = abs
		}
	}
	loginUIExe := exe
	if strings.TrimSpace(cfg.loginUI) != "" {
		if abs, err := filepath.Abs(cfg.loginUI); err == nil {
			loginUIExe = abs
		} else {
			loginUIExe = cfg.loginUI
		}
	}

	backendChoice, err := accounts.ParseAccountBackend(cfg.accountBackend)
	if err != nil {
		log.Fatalf("invalid account backend: %v", err)
	}
	homeDir, homeErr := os.UserHomeDir()
	hasHome := homeErr == nil && homeDir != ""
	if !hasHome {
		log.Printf("home directory unavailable, using temporary launcher directories: %v", homeErr)
		homeDir = os.TempDir()
	}
	paths := resolveLinuxPaths(os.Getenv, homeDir)
	dataDir := paths.Data
	localDir := filepath.Join(dataDir, "local")
	logsDir := filepath.Join(dataDir, "logs")
	dataDirOK := hasHome
	for _, dir := range []string{paths.Data, localDir, logsDir, paths.Config, paths.Cache} {
		if err := ensurePrivateDir(dir); err != nil {
			log.Printf("private directory unavailable (%s): %v", dir, err)
			dataDirOK = false
		}
	}

	selfExe, _ := os.Executable()
	var closeAccountsDB func()
	defer func() {
		if closeAccountsDB != nil {
			closeAccountsDB()
		}
	}()
	var accountStore linuxAccountStore = accounts.NewMemoryStore()
	if hasHome && dataDirOK {
		protector, err := accounts.OpenLinuxKeyProtector(context.Background(), accounts.LinuxOptions{
			Backend:        backendChoice,
			PromptPassword: passwordPromptFor(selfExe),
			Logf:           log.Printf,
		})
		if err != nil {
			log.Fatalf("account backend unavailable: %v", err)
		}
		if protector != nil {
			store, closeFn, err := openLinuxAccounts(context.Background(), dataDir, protector)
			if err != nil {
				log.Printf("persistent account store unavailable, using memory session: %v", err)
			} else {
				accountStore = store
				closeAccountsDB = closeFn
			}
		}
	} else if !hasHome {
		log.Printf("persistent account store disabled without a home directory, using memory session")
	} else {
		log.Printf("persistent account store unavailable because a private directory is unsafe, using memory session")
	}
	uitext.Register()

	model := state.InitialNormal()
	mainShell := launcher.NewShell(model)
	mainShell.FixedWindow = true
	mainShell.DataDir = dataDir
	mainShell.LocalDataDir = localDir
	mainShell.LogsDir = logsDir
	store := &linuxStore{pref: launcher.ManagedPreferences{GameRoot: cfg.gameRoot}}
	mainShell.ManagedStore = store
	if cfg.gameRoot != "" {
		mainShell.InitialManagedRoot = cfg.gameRoot
	}
	backend := &linuxManagedBackend{cfg: cfg, accounts: accountStore, opener: loginUIExe}
	mainShell.ManagedBackend = backend
	mainShell.OpenURL = openExternal
	mainShell.HomeAccounts = func(ctx context.Context, _ uint64) ([]state.SavedAccount, string, error) {
		list, last, err := accountStore.ListBasic(ctx)
		if err != nil {
			return nil, "", err
		}
		out := make([]state.SavedAccount, 0, len(list))
		for _, account := range list {
			out = append(out, state.SavedAccount{ID: account.ID, Label: account.Label})
		}
		return out, last, nil
	}
	mainShell.HomeAccountUse = func(_ context.Context, id string) error {
		return accountStore.SetLast(id)
	}

	mygo.App.WhenReady(func() {
		winOpts := mygo.WindowOptions{
			Title:             "Oddward",
			Width:             1280,
			Height:            720,
			MinWidth:          1280,
			MinHeight:         720,
			MaxWidth:          1280,
			MaxHeight:         720,
			DisableResize:     true,
			DisableMaximize:   true,
			DisableFullScreen: true,
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			BackgroundColor:   "#0D1218",
		}
		winOpts.Content = ui.View(mainShell.View)
		w := mygo.NewWindow(winOpts)
		if w == nil {
			log.Print("failed to create launcher window")
			mygo.App.Quit()
			return
		}
		pickDirectory := func(ctx context.Context, title, label string) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: title, ButtonLabel: label, Directory: true})
			if err != nil {
				return "", err
			}
			if len(paths) == 0 {
				return "", nil
			}
			return paths[0], nil
		}
		mainShell.PickGameDirectory = func(ctx context.Context) (string, error) {
			return pickDirectory(ctx, launcher.Localize("定位已有的异环游戏"), launcher.Localize("选择游戏目录"))
		}
		mainShell.PickLibraryTarget = func(ctx context.Context) (string, error) {
			return pickDirectory(ctx, launcher.Localize("选择独立空目录或上次任务的目标目录"), launcher.Localize("选择目标目录"))
		}
		mainShell.PickWishImport = func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: launcher.Localize("导入抽卡档案"), Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		}
		mainShell.PickGalleryDirectory = func(ctx context.Context, title string) (string, error) {
			return pickDirectory(ctx, title, launcher.Localize("选择文件夹"))
		}
		mainShell.PickGalleryExportFile = func(ctx context.Context, suggested string) (string, error) {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: launcher.Localize("导出摄影作品"), DefaultPath: suggested})
			return path, err
		}
		mainShell.PickPlayTimeExport = func(ctx context.Context, suggested string, format state.PlayTimeExportFormat) (string, error) {
			ext := "json"
			if format == state.PlayTimeExportCSV {
				ext = "csv"
			}
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: launcher.Localize("导出游戏时长记录"), DefaultPath: suggested, Filters: []mygo.FileFilter{{Name: "导出", Extensions: []string{ext}}}})
			if err != nil {
				return "", err
			}
			if path != "" && !strings.EqualFold(filepath.Ext(path), "."+ext) {
				path += "." + ext
			}
			return path, nil
		}
		mainShell.WriteClipboardImage = func(data []byte) error { return mygo.Clipboard.WriteImage(data) }
		mainShell.OpenFolder = func(path string) {
			if path == "" {
				return
			}
			go func() {
				if err := mygo.Shell.OpenPath(path); err != nil {
					log.Printf("open folder failed: %v", err)
				}
			}()
		}
		mainShell.RevealFile = func(path string) {
			if path != "" {
				go mygo.Shell.ShowItemInFolder(path)
			}
		}
		mainShell.Minimize = w.Minimize
		mainShell.CloseWindow = w.Close
		mainShell.HideWindow = w.Hide
		mainShell.RequestFrame = w.Invalidate
		w.OnClose(func(_ *mygo.CloseEvent) {
			mainShell.Dispose()
		})
	})
	mygo.App.OnWindowAllClosed(func() {
		mygo.App.Quit()
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("launcher stopped with error: %v", err)
		os.Exit(1)
	}
}
