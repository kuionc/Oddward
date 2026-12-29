// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"testing"
)

func TestProbeLinuxAccountBackendsReportsAvailabilityWithoutPrompting(t *testing.T) {
	probe := probeLinuxAccountBackends(context.Background(),
		func(context.Context) error { return nil },
		func(context.Context) (string, error) { return "已解锁", nil })
	if !probe.SecretServiceAvailable || probe.SecretServiceError != "" || !probe.BitwardenAvailable || probe.BitwardenSummary != "已解锁" || probe.BitwardenError != "" {
		t.Fatalf("probe = %+v", probe)
	}
	probe = probeLinuxAccountBackends(context.Background(),
		func(context.Context) error { return errors.New("The name is not activatable") },
		func(context.Context) (string, error) {
			return "", errors.New("Bitwarden CLI is not logged in; run bw login first")
		})
	if probe.SecretServiceAvailable || probe.SecretServiceError == "" || probe.BitwardenAvailable || probe.BitwardenError == "" {
		t.Fatalf("unavailable probe = %+v", probe)
	}
}

func TestProbeSecretServiceUsesSessionAndSearchWithoutMutation(t *testing.T) {
	fake := &fakeSecretClient{}
	if err := probeSecretServiceAvailabilityWith(context.Background(), func() (secretServiceClient, error) { return fake, nil }); err != nil {
		t.Fatal(err)
	}
	if !fake.closed || fake.createdSecret.Value != nil || fake.gotSecret {
		t.Fatalf("probe mutated secret service: %+v", fake)
	}
	if err := probeSecretServiceAvailabilityWith(context.Background(), func() (secretServiceClient, error) { return nil, errors.New("no bus") }); err == nil {
		t.Fatal("dial failure accepted")
	}
}
