// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package session

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/broker"
	"github.com/nerv-base/Oddward/internal/cnlogin/laohu"
	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
	"github.com/nerv-base/Oddward/internal/cnlogin/sdkhost"
	"github.com/nerv-base/Oddward/internal/cnlogin/weboverlay"
	"github.com/nerv-base/Oddward/internal/process"
)

// ErrStarted reports a second Start on one plan.
var ErrStarted = errors.New("cnlogin/session: plan already started")

// Config is the launcher-supplied input of one native CN login session.
type Config struct {
	// Root is the game installation root. It is inspected and locked for the
	// duration of the plan.
	Root string
	// ElevatedHost moves only SDK IPC and game creation to the same executable's
	// restricted elevated mode. Accounts, HTTP and the login UI stay here.
	ElevatedHost bool
	// LoginUI is the path of the login window helper executable.
	LoginUI string
	// LoginUIArgs holds optional fixed internal role arguments (for example
	// []string{loginui.Mode} for the built-in MyGo login helper).
	LoginUIArgs []string
	// WebUI is the optional path of the isolated in-game web activity WebView2
	// overlay helper executable. When empty, web events open in OpenURL.
	WebUI string
	// WebUIArgs holds fixed internal role arguments for WebUI (weboverlay.Mode).
	WebUIArgs []string
	// HostExecutable is the executable the game reports as its launcher. It
	// defaults to the running process.
	HostExecutable string
	// Accounts is the saved-account store. It is required.
	Accounts Accounts
	// HTTPClient is the shared launcher HTTP client. A default is used when
	// nil.
	HTTPClient *http.Client
	// LauncherVersion is reported to the login service when the installation
	// has no readable ResVersion. It must normalize to 2–4 numeric parts;
	// anything else is reported as 0.0.0.0.
	LauncherVersion string
	// OSVersion is reported as the operating system. A Windows 10 default is
	// used when empty.
	OSVersion string
	// OpenURL opens a validated http/https in-game web event URL in the system
	// browser inside the ordinary-privilege launcher process.
	OpenURL func(string)
	// Now is the clock. It defaults to time.Now.
	Now func() time.Time
}

// Plan is a prepared native CN login: the installation is inspected, no
// process is running, and the host and game can be started.
type Plan struct {
	cfg      Config
	prepared *launch.Prepared
	info     launch.Info

	mu      sync.Mutex
	started bool
	closed  bool
}

// Prepare inspects root and returns a plan that starts the native login flow.
func Prepare(ctx context.Context, cfg Config) (*Plan, error) {
	if cfg.Accounts == nil {
		return nil, errors.New("cnlogin/session: accounts store is required")
	}
	if cfg.Root == "" {
		return nil, errors.New("cnlogin/session: game root is required")
	}
	prepared, err := launch.Prepare(ctx, cfg.Root)
	if err != nil {
		return nil, err
	}
	return &Plan{cfg: cfg, prepared: prepared, info: prepared.Info()}, nil
}

// Summary describes the plan for the launcher's compatibility line.
func (p *Plan) Summary() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	info := p.info
	return "国服原生登录：" + info.Profile.Name + "（SDK " + info.Profile.SDKVersion +
		"，NTEGame.exe " + shortHash(info.Profile.LauncherSHA256) + "…）"
}

// Start starts the SDK host and the game, then returns the running session.
//
// The game may already be running when the SDK binding fails; that failure is
// kept in the session so the caller can still observe and close the game. Start
// therefore returns a non-nil session with a nil error once the game process
// exists.
func (p *Plan) Start(ctx context.Context) (*Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, ErrClosed
	}
	if p.started {
		return nil, ErrStarted
	}
	if p.cfg.ElevatedHost {
		// The elevated process revalidates the installation and owns the single
		// instance gate before creating either the SDK host or the game.
		if err := p.prepared.Close(); err != nil {
			return nil, err
		}
		client, err := broker.Start(ctx, p.cfg.Root)
		if err != nil {
			return nil, err
		}
		p.started = true
		p.info.InstalledVersion = client.InstalledVersion()
		s := newSession(p.deps(newBrokerHost(client), client))
		go s.loop()
		return s, nil
	}
	hostExecutable := p.cfg.HostExecutable
	if hostExecutable == "" {
		executable, err := os.Executable()
		if err != nil {
			return nil, err
		}
		hostExecutable = executable
	}
	host, err := sdkhost.New(ctx, sdkhost.Options{Profile: p.prepared.Info().Profile, HostExecutable: hostExecutable})
	if err != nil {
		return nil, err
	}
	game, gameErr := p.prepared.Start(ctx, launch.Options{
		PipeName:           host.PipeName(),
		ConnectedClientPID: host.ConnectedClientPID,
	})
	if game == nil {
		_ = host.Close()
		if gameErr == nil {
			gameErr = errors.New("cnlogin/session: the game was not created")
		}
		return nil, gameErr
	}
	p.started = true
	s := newSession(p.deps(newHostAdapter(host), game))
	if gameErr != nil {
		s.st.setupErr = gameErr
	} else {
		identity := game.Identity()
		if err := s.deps.host.BindGame(identity.PID, identity.CreationTime); err != nil {
			s.st.setupErr = err
		}
	}
	go s.loop()
	return s, nil
}

// Close releases an unused plan. It does not stop a started session.
func (p *Plan) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	return p.prepared.Close()
}

// deps binds the real Windows implementations to the login flow.
func (p *Plan) deps(host Host, game Game) deps {
	now := p.cfg.Now
	if now == nil {
		now = time.Now
	}
	client := p.cfg.HTTPClient
	uiConfig := loginui.Config{Executable: p.cfg.LoginUI, Args: p.cfg.LoginUIArgs}
	webConfig := weboverlay.Config{Executable: p.cfg.WebUI, Args: p.cfg.WebUIArgs}
	if binder, ok := host.(interface {
		BindOverlay(context.Context, process.Identity, uintptr, uintptr) error
	}); ok {
		uiConfig.BindWindow = binder.BindOverlay
		webConfig.BindWindow = binder.BindOverlay
	}
	if binder, ok := host.(interface {
		EmbedOverlay(context.Context, process.Identity, uintptr, uintptr) error
	}); ok {
		uiConfig.EmbedWindow = binder.EmbedOverlay
		webConfig.EmbedWindow = binder.EmbedOverlay
	}
	var startWebUI func(ctx context.Context, initial weboverlay.ContextData) (WebUI, error)
	if webConfig.Executable != "" {
		startWebUI = func(ctx context.Context, initial weboverlay.ContextData) (WebUI, error) {
			return weboverlay.Start(ctx, webConfig, initial)
		}
	}
	return deps{
		host:     host,
		game:     game,
		accounts: p.cfg.Accounts,
		ui: func(ctx context.Context, model loginui.Model) (UI, error) {
			return loginui.Start(ctx, uiConfig, model)
		},
		welcome: func(ctx context.Context, model loginui.Model) (UI, error) {
			return loginui.Start(ctx, uiConfig, model)
		},
		webUI: startWebUI,
		loadConfig: func(ctx context.Context, key [16]byte) (laohu.Config, error) {
			return loadBootConfig(ctx, p.cfg.Root, key)
		},
		newClient: func(ctx context.Context, cfg laohu.Config, key laohu.AppKey, deviceID string) (*laohu.Client, error) {
			c, err := laohu.NewClient(cfg, laohu.Options{
				HTTPClient:       client,
				InstalledVersion: p.installedVersion(),
				DeviceID:         deviceID,
				OSVersion:        p.osVersion(),
				AppKey:           key,
				Now:              now,
			})
			if err != nil {
				return nil, err
			}
			if err := c.Init(ctx); err != nil {
				c.Close()
				return nil, err
			}
			return c, nil
		},
		openURL:    p.cfg.OpenURL,
		appVersion: p.installedVersion(),
		osVersion:  p.osVersion(),
		now:        now,
	}
}

func shortHash(hash string) string {
	if len(hash) <= 8 {
		return hash
	}
	return hash[:8]
}
