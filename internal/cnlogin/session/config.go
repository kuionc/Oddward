// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/bootcfg"
	"github.com/nerv-base/Oddward/internal/cnlogin/laohu"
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
	// LoginUIEnv supplies the complete environment for each interactive Linux
	// login window helper. It is called immediately before the helper starts,
	// never for the inactive welcome banner, and ignored on Windows.
	LoginUIEnv func() []string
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
	// Proton configures the Linux Proton helper host. It is required on Linux
	// and ignored on Windows.
	Proton *ProtonConfig
}

// ProtonConfig describes how Linux starts the Windows cnhelper.exe inside a
// Proton prefix and which Windows game root the helper should launch.
type ProtonConfig struct {
	// Path is the absolute Linux path of the Proton "proton" entry point.
	Path string
	// CompatData is the absolute Linux path of STEAM_COMPAT_DATA_PATH.
	CompatData string
	// WorkDir is the helper working directory. It defaults to CompatData.
	WorkDir string
	// ClientInstallPath is exported as STEAM_COMPAT_CLIENT_INSTALL_PATH.
	ClientInstallPath string
	// HelperPath is the absolute Linux path of cnhelper.exe.
	HelperPath string
	// WindowsRoot is the game install root as seen inside the prefix, for
	// example C:\Neverness To Everness.
	WindowsRoot string
	// Env holds additional environment variables for the Proton process.
	Env []string
	// Wrapper is an optional wrapper argv prefix before Proton, for example
	// gamescope, gamemoderun or mangohud. The wrapper runs without a shell.
	Wrapper []string
	// StartTimeout bounds helper startup. It defaults to helperipc's timeout.
	StartTimeout time.Duration
}

const (
	// bootConfigRelativePath is the Qt resource holding the CN login
	// configuration. It is named after the application id (1289).
	bootConfigRelativePath = "NTELauncher/ResData/1289.dat"
	maxBootConfigSize      = 64 << 20
)

// loadBootConfig reads and decrypts the boot configuration of root with the
// app-key tail the game sent during SDK registration.
func loadBootConfig(ctx context.Context, root string, key [16]byte) (laohu.Config, error) {
	if err := ctx.Err(); err != nil {
		return laohu.Config{}, err
	}
	path := filepath.Join(root, filepath.FromSlash(bootConfigRelativePath))
	file, err := os.Open(path)
	if err != nil {
		return laohu.Config{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return laohu.Config{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBootConfigSize {
		return laohu.Config{}, fmt.Errorf("cnlogin/session: boot configuration has an unexpected size")
	}
	resource := make([]byte, info.Size())
	if _, err := io.ReadFull(file, resource); err != nil {
		return laohu.Config{}, err
	}
	defer clear(resource)
	plain, err := bootcfg.Decode(resource, key)
	if err != nil {
		return laohu.Config{}, err
	}
	defer clear(plain)
	return laohu.ParseConfig(plain)
}

func shortHash(hash string) string {
	if len(hash) <= 8 {
		return hash
	}
	return hash[:8]
}
