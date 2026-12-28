// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// AccountBackend selects how the Oddward master key is stored on Linux.
type AccountBackend string

const (
	BackendAuto          AccountBackend = "auto"
	BackendSecretService AccountBackend = "secret-service"
	BackendBitwarden     AccountBackend = "bitwarden"
	BackendMemory        AccountBackend = "memory"
)

// ParseAccountBackend parses an --account-backend value or environment value.
func ParseAccountBackend(value string) (AccountBackend, error) {
	switch AccountBackend(strings.ToLower(strings.TrimSpace(value))) {
	case "", BackendAuto:
		return BackendAuto, nil
	case BackendSecretService:
		return BackendSecretService, nil
	case BackendBitwarden:
		return BackendBitwarden, nil
	case BackendMemory:
		return BackendMemory, nil
	default:
		return "", fmt.Errorf("accounts: unknown account backend %q (use auto, secret-service, bitwarden or memory)", value)
	}
}

// PasswordPrompt asks the user for a secret without writing it to disk.
type PasswordPrompt func(ctx context.Context) (string, error)

// LinuxOptions configures Linux master-key selection.
type LinuxOptions struct {
	Backend        AccountBackend
	PromptPassword PasswordPrompt
	Logf           func(format string, args ...any)
}

// OpenLinuxKeyProtector selects the requested master-key backend. A nil
// protector with a nil error means the launcher must use its in-memory session
// fallback: the backend was explicitly memory, unavailable, or the user
// dismissed its unlock prompt. No account data is written to disk in that case.
func OpenLinuxKeyProtector(ctx context.Context, opts LinuxOptions) (KeyProtector, error) {
	choice, err := ParseAccountBackend(string(opts.Backend))
	if err != nil {
		return nil, err
	}
	if opts.Backend == "" {
		choice = BackendAuto
	}
	openSecretService := func(ctx context.Context) (KeyProtector, error) {
		return newSecretServiceProtector(ctx)
	}
	openBitwarden := func(ctx context.Context) (KeyProtector, error) {
		path, err := findBitwardenCLI()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrKeyUnavailable, err)
		}
		return newBitwardenProtector(ctx, path, opts.PromptPassword)
	}
	return selectLinuxProtector(ctx, choice, openSecretService, openBitwarden, opts.Logf)
}

func selectLinuxProtector(
	ctx context.Context,
	choice AccountBackend,
	openSecretService func(context.Context) (KeyProtector, error),
	openBitwarden func(context.Context) (KeyProtector, error),
	logf func(string, ...any),
) (KeyProtector, error) {
	logFailure := func(name string, err error) {
		if logf != nil && err != nil {
			logf("account backend %s unavailable, using memory session: %v", name, err)
		}
	}
	switch choice {
	case BackendMemory:
		return nil, nil
	case BackendSecretService:
		p, err := openSecretService(ctx)
		if err != nil {
			logFailure("secret-service", err)
			return nil, nil
		}
		return p, nil
	case BackendBitwarden:
		p, err := openBitwarden(ctx)
		if err != nil {
			logFailure("bitwarden", err)
			return nil, nil
		}
		return p, nil
	case BackendAuto:
		p, err := openSecretService(ctx)
		if err == nil {
			return p, nil
		}
		logFailure("secret-service", err)
		if errors.Is(err, errKeyCancelled) {
			return nil, nil
		}
		p, err = openBitwarden(ctx)
		if err == nil {
			return p, nil
		}
		logFailure("bitwarden", err)
		return nil, nil
	default:
		return nil, fmt.Errorf("accounts: unknown account backend %q", choice)
	}
}
