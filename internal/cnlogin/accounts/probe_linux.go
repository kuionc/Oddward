// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"fmt"
)

// LinuxBackendProbe reports non-destructive availability of the two Linux
// master-key backends. It never creates or unlocks keyring items.
type LinuxBackendProbe struct {
	SecretServiceAvailable bool
	SecretServiceError     string
	BitwardenAvailable     bool
	BitwardenError         string
	BitwardenSummary       string
}

// ProbeLinuxAccountBackends probes Secret Service and Bitwarden CLI availability
// without prompting for a password or storing a master key.
func ProbeLinuxAccountBackends(ctx context.Context) LinuxBackendProbe {
	return probeLinuxAccountBackends(ctx, probeSecretServiceAvailability, probeBitwardenAvailability)
}

func probeLinuxAccountBackends(ctx context.Context, secret func(context.Context) error, bitwarden func(context.Context) (string, error)) LinuxBackendProbe {
	var out LinuxBackendProbe
	if err := secret(ctx); err != nil {
		out.SecretServiceError = err.Error()
	} else {
		out.SecretServiceAvailable = true
	}
	if summary, err := bitwarden(ctx); err != nil {
		out.BitwardenError = err.Error()
	} else {
		out.BitwardenAvailable = true
		out.BitwardenSummary = summary
	}
	return out
}

func probeSecretServiceAvailability(ctx context.Context) error {
	return probeSecretServiceAvailabilityWith(ctx, dialSecretService)
}

func probeSecretServiceAvailabilityWith(ctx context.Context, dial func(context.Context) (secretServiceClient, error)) error {
	client, err := dial(ctx)
	if err != nil {
		return fmt.Errorf("connect session bus: %v", err)
	}
	defer client.Close()
	if _, err := client.OpenSession(ctx); err != nil {
		return fmt.Errorf("open secret service session: %v", err)
	}
	if _, _, err := client.SearchItems(ctx, secretServiceAttrs); err != nil {
		return fmt.Errorf("search secret service: %v", err)
	}
	return nil
}

func probeBitwardenAvailability(ctx context.Context) (string, error) {
	path, err := findBitwardenCLI()
	if err != nil {
		return "", errors.New("Bitwarden CLI is not installed")
	}
	b := newBitwardenBackend(path, nil)
	status, err := b.status(ctx)
	if err != nil {
		return "", err
	}
	switch status {
	case "unlocked":
		if b.session == "" {
			return "", errors.New("Bitwarden CLI reports unlocked without a session; run bw unlock")
		}
		return "已解锁", nil
	case "locked":
		return "已锁定（启动时将提示解锁）", nil
	case "unauthenticated":
		return "", errors.New("Bitwarden CLI is not logged in; run bw login first")
	default:
		return "", fmt.Errorf("Bitwarden CLI status is %q", status)
	}
}
