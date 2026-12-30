// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestTrayHostAvailableDoesNotBlockOnHangingBus(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "bus")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
		done  = make(chan struct{})
	)
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+socket)

	result := make(chan bool, 1)
	go func() { result <- trayHostAvailable() }()
	select {
	case got := <-result:
		if got {
			t.Fatal("hanging session bus reported an available tray host")
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("trayHostAvailable blocked the caller on an unresponsive D-Bus")
	}
}

func waitForTrayProbe(t *testing.T, p *trayHostProbe, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		ok := cond()
		p.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for tray probe state")
}

func TestTrayHostProbeExpiredTrueIsConservativeAndRefreshes(t *testing.T) {
	var (
		nowMu sync.Mutex
		now   = time.Unix(100, 0)
	)
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}
	var (
		callsMu sync.Mutex
		calls   int
	)
	probe := func(context.Context) bool {
		callsMu.Lock()
		calls++
		n := calls
		callsMu.Unlock()
		return n == 1
	}
	p := newTrayHostProbe(probe)
	p.now = clock
	p.refresh = 10 * time.Second
	p.timeout = time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	waitForTrayProbe(t, p, func() bool { return p.known && p.available && !p.probing })
	if !p.Available() {
		t.Fatal("fresh available probe was not reported")
	}
	// Expire the cached true; the call must report false, not the stale true.
	advance(11 * time.Second)
	if p.Available() {
		t.Fatal("expired true was returned as available")
	}
	waitForTrayProbe(t, p, func() bool { return !p.probing && p.known && !p.available })
	callsMu.Lock()
	gotCalls := calls
	callsMu.Unlock()
	if gotCalls < 2 {
		t.Fatalf("expired probe did not refresh, calls=%d", gotCalls)
	}
	if p.Available() {
		t.Fatal("refreshed false reported available")
	}
}

func TestTrayHostProbeTimeoutResetsProbingAndAllowsRetry(t *testing.T) {
	var (
		nowMu sync.Mutex
		now   = time.Unix(200, 0)
	)
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	var (
		callsMu sync.Mutex
		calls   int
	)
	started := make(chan int, 4)
	probe := func(context.Context) bool {
		callsMu.Lock()
		calls++
		n := calls
		callsMu.Unlock()
		started <- n
		if n == 1 {
			// Deliberately ignore ctx, like a blocked D-Bus Dial.
			<-block
			return true
		}
		return true
	}
	p := newTrayHostProbe(probe)
	p.now = clock
	p.timeout = 20 * time.Millisecond
	p.refresh = 10 * time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	if n := <-started; n != 1 {
		t.Fatalf("first probe call = %d", n)
	}
	waitForTrayProbe(t, p, func() bool { return !p.probing && p.known && !p.available })
	if p.Available() {
		t.Fatal("timed out probe reported available")
	}
	nowMu.Lock()
	now = now.Add(11 * time.Second)
	nowMu.Unlock()
	if p.Available() {
		t.Fatal("unknown/failed tray host reported available while refreshing")
	}
	select {
	case n := <-started:
		if n != 2 {
			t.Fatalf("second probe call = %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("probe was not retried after timeout")
	}
	waitForTrayProbe(t, p, func() bool { return !p.probing && p.known && p.available })
	if !p.Available() {
		t.Fatal("successful retry probe was not reported")
	}
}

func TestTrayHostProbeLateResultCannotOverwriteNewerProbe(t *testing.T) {
	var (
		nowMu sync.Mutex
		now   = time.Unix(300, 0)
	)
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	releaseFirst := make(chan struct{})
	firstReturned := make(chan struct{})
	var (
		callsMu sync.Mutex
		calls   int
	)
	probe := func(context.Context) bool {
		callsMu.Lock()
		calls++
		n := calls
		callsMu.Unlock()
		if n == 1 {
			defer close(firstReturned)
			<-releaseFirst
			return true
		}
		return false
	}
	p := newTrayHostProbe(probe)
	p.now = clock
	p.timeout = 20 * time.Millisecond
	p.refresh = 10 * time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	waitForTrayProbe(t, p, func() bool { return !p.probing && p.known && !p.available })
	nowMu.Lock()
	now = now.Add(11 * time.Second)
	nowMu.Unlock()
	if p.Available() {
		t.Fatal("stale timed-out probe reported available")
	}
	waitForTrayProbe(t, p, func() bool { return !p.probing && p.known && !p.available })
	callsMu.Lock()
	gotCalls := calls
	callsMu.Unlock()
	if gotCalls < 2 {
		t.Fatalf("newer probe did not run, calls=%d", gotCalls)
	}
	close(releaseFirst)
	select {
	case <-firstReturned:
	case <-time.After(time.Second):
		t.Fatal("old probe did not return")
	}
	time.Sleep(20 * time.Millisecond)
	if p.Available() {
		t.Fatal("late old probe overwrote the newer false result")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.known || p.available || p.probing {
		t.Fatalf("unexpected probe state after late result: known=%v available=%v probing=%v", p.known, p.available, p.probing)
	}
}

func TestTrayHostProbeWatcherDisappearsInvalidatesFreshTrue(t *testing.T) {
	var (
		callsMu sync.Mutex
		calls   int
	)
	p := newTrayHostProbe(func(context.Context) bool {
		callsMu.Lock()
		calls++
		callsMu.Unlock()
		return true
	})
	p.timeout = time.Second
	p.refresh = 10 * time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	waitForTrayProbe(t, p, func() bool { return p.known && p.available && !p.probing })
	if !p.Available() {
		t.Fatal("fresh available probe was not reported")
	}
	// The watcher vanished inside the freshness window: the next decision must
	// immediately take the conservative path, with no probe wait.
	p.Notify(false)
	if p.Available() {
		t.Fatal("watcher disappearance left a fresh true cache")
	}
	p.mu.Lock()
	known, available, probing, gotCalls := p.known, p.available, p.probing, calls
	p.mu.Unlock()
	if !known || available || probing || gotCalls != 1 {
		t.Fatalf("state after disappearance: known=%v available=%v probing=%v calls=%d", known, available, probing, gotCalls)
	}
}

func TestTrayHostProbeWatcherAppearsOverridesFreshFalse(t *testing.T) {
	p := newTrayHostProbe(func(context.Context) bool { return false })
	p.timeout = time.Second
	p.refresh = 10 * time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	waitForTrayProbe(t, p, func() bool { return p.known && !p.available && !p.probing })
	if p.Available() {
		t.Fatal("fresh false probe reported available")
	}
	// A panel started inside the freshness window: hiding becomes safe now.
	p.Notify(true)
	if !p.Available() {
		t.Fatal("watcher appearance inside fresh false window was not reported")
	}
}

func TestTrayHostProbeNotifyDiscardsInFlightProbe(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan struct{})
	p := newTrayHostProbe(func(context.Context) bool {
		defer close(finished)
		<-release
		return true
	})
	p.timeout = time.Second
	p.refresh = 10 * time.Second
	if p.Available() {
		t.Fatal("unknown tray host reported available")
	}
	waitForTrayProbe(t, p, func() bool { return p.probing })
	p.Notify(false)
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("old probe did not finish")
	}
	time.Sleep(20 * time.Millisecond)
	if p.Available() {
		t.Fatal("stale in-flight probe overwrote the watcher notification")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.known || p.available || p.probing {
		t.Fatalf("unexpected state after stale in-flight probe: known=%v available=%v probing=%v", p.known, p.available, p.probing)
	}
}

func TestTrayWatcherNameOwnerChangedSignal(t *testing.T) {
	signal := func(name string, body ...any) *dbus.Signal {
		return &dbus.Signal{Name: name, Body: body}
	}
	if available, relevant := trayWatcherNameOwnerChanged(signal(
		"org.freedesktop.DBus.NameOwnerChanged",
		statusNotifierWatcherName, ":1.42", "",
	)); !relevant || available {
		t.Fatalf("watcher disappear = available %v relevant %v, want false true", available, relevant)
	}
	if available, relevant := trayWatcherNameOwnerChanged(signal(
		"org.freedesktop.DBus.NameOwnerChanged",
		statusNotifierWatcherName, "", ":1.43",
	)); !relevant || !available {
		t.Fatalf("watcher appear = available %v relevant %v, want true true", available, relevant)
	}
	if _, relevant := trayWatcherNameOwnerChanged(signal(
		"org.freedesktop.DBus.NameOwnerChanged",
		"org.example.Other", ":1.1", "",
	)); relevant {
		t.Fatal("unrelated name change was treated as watcher signal")
	}
	if _, relevant := trayWatcherNameOwnerChanged(signal(
		"org.freedesktop.DBus.NameAcquired",
		statusNotifierWatcherName,
	)); relevant {
		t.Fatal("unrelated signal was treated as watcher signal")
	}
	if _, relevant := trayWatcherNameOwnerChanged(nil); relevant {
		t.Fatal("nil signal was treated as watcher signal")
	}
}
