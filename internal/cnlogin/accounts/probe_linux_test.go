// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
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
	if err := probeSecretServiceAvailabilityWith(context.Background(), func(context.Context) (secretServiceClient, error) { return fake, nil }); err != nil {
		t.Fatal(err)
	}
	if !fake.closed || fake.createdSecret.Value != nil || fake.gotSecret {
		t.Fatalf("probe mutated secret service: %+v", fake)
	}
	if err := probeSecretServiceAvailabilityWith(context.Background(), func(context.Context) (secretServiceClient, error) { return nil, errors.New("no bus") }); err == nil {
		t.Fatal("dial failure accepted")
	}
}

func TestProbeSecretServiceHonorsDeadlineWhenBusHangs(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "bus")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	conns := make(chan net.Conn, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns <- conn
		}
	}()
	defer func() {
		_ = listener.Close()
		for {
			select {
			case conn := <-conns:
				_ = conn.Close()
			default:
				return
			}
		}
	}()
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+socket)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = probeSecretServiceAvailability(ctx)
	if err == nil {
		t.Fatal("hanging session bus accepted as available")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("probe waited %v for hanging session bus, want cancellation near deadline", elapsed)
	}
}
