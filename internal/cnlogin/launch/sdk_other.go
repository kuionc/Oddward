// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package launch

import (
	"context"
	"sync"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
)

// Linux only inspects the installation with the built-in profile table. The
// Windows helper inside the Proton prefix performs the authoritative SDK
// verification and game launch.
var officialSDK = sdkDiscovery{}

type sdkDiscovery struct {
	mu    sync.Mutex
	cache map[sdkHashes]cnproto.Profile
}

type sdkHashes struct{ launcher, bridge string }

// VerifiedProfile reports whether p is one of the built-in profiles.
func VerifiedProfile(p cnproto.Profile) bool { return officialSDK.verified(p) }

func (d *sdkDiscovery) verified(p cnproto.Profile) bool {
	known, err := cnproto.ResolveProfile(p.LauncherSHA256, p.BridgeSHA256)
	return err == nil && known == p
}

func (d *sdkDiscovery) resolve(_ context.Context, _ Info, launcher, bridge string) (cnproto.Profile, error) {
	if p, err := cnproto.ResolveProfile(launcher, bridge); err == nil {
		return p, nil
	}
	return cnproto.Profile{}, ErrUnsupportedSDK
}

// InspectLocal inspects an installation on a non-Windows host for the Linux
// Proton path. The built-in profile table is still preferred, but an unknown
// SDK hash is not rejected here: the Windows helper inside the Proton prefix
// performs the authoritative SDK verification before starting the game.
func InspectLocal(ctx context.Context, root string) (Info, error) {
	return InspectLocalWithPrefix(ctx, root, "")
}

// InspectLocalWithPrefix inspects an installation with the selected Proton
// prefix so C:/Z: bridge pointers resolve through its dosdevices mappings.
func InspectLocalWithPrefix(ctx context.Context, root, prefix string) (Info, error) {
	info, err := inspectWithPrefix(ctx, root, prefix, func(_ context.Context, _ Info, launcher, bridge string) (cnproto.Profile, error) {
		if p, err := cnproto.ResolveProfile(launcher, bridge); err == nil {
			return p, nil
		}
		return cnproto.Profile{Name: "Proton helper", SDKVersion: "Windows helper verified", LauncherSHA256: launcher, BridgeSHA256: bridge}, nil
	})
	return info, err
}
