// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"

	"github.com/nerv-base/Oddward/internal/launcher"
)

// startTestTrayBus launches a private dbus-daemon so tray host tests exercise
// real D-Bus handshakes without touching the user's session bus or data.
func startTestTrayBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	dir := t.TempDir()
	socket := filepath.Join(dir, "bus")
	config := filepath.Join(dir, "bus.conf")
	conf := fmt.Sprintf(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`, socket)
	if err := os.WriteFile(config, []byte(conf), 0o600); err != nil {
		t.Fatalf("write dbus config: %v", err)
	}
	cmd := exec.Command(daemon,
		"--nofork",
		"--nopidfile",
		"--nosyslog",
		"--print-address=1",
		"--config-file="+config,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("dbus stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	type readResult struct {
		line string
		err  error
	}
	read := make(chan readResult, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		read <- readResult{line: line, err: err}
	}()
	var address string
	select {
	case r := <-read:
		if r.err != nil {
			t.Fatalf("read dbus address: %v (stderr: %s)", r.err, stderr.String())
		}
		address = strings.TrimSpace(r.line)
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for dbus-daemon address (stderr: %s)", stderr.String())
	}
	if address == "" {
		t.Fatalf("dbus-daemon returned an empty address (stderr: %s)", stderr.String())
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
	return address
}

func TestTrayDialBusConnectionSurvivesDialContextCancel(t *testing.T) {
	startTestTrayBus(t)
	ctx, cancel := context.WithCancel(context.Background())
	conn, err := dialTrayBus(ctx)
	if err != nil {
		t.Fatalf("dialTrayBus: %v", err)
	}
	defer conn.Close()
	// The caller cancels the short dial/handshake context right after dialing.
	cancel()
	time.Sleep(50 * time.Millisecond)
	if !conn.Connected() {
		t.Fatal("connection was closed when the dial context was canceled")
	}
	callCtx, cancelCall := context.WithTimeout(context.Background(), time.Second)
	defer cancelCall()
	var owned bool
	call := conn.BusObject().CallWithContext(callCtx, "org.freedesktop.DBus.NameHasOwner", 0, statusNotifierWatcherName)
	if call.Err != nil {
		t.Fatalf("D-Bus call after dial context cancellation: %v", call.Err)
	}
	if err := call.Store(&owned); err != nil {
		t.Fatalf("store NameHasOwner result: %v", err)
	}
	if owned {
		t.Fatal("private test bus unexpectedly owns the watcher name")
	}
}

func TestTrayHostWatchConnectionStaysConnectedAfterHandshake(t *testing.T) {
	startTestTrayBus(t)
	p := newTrayHostProbe(probeTrayHost)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.watchConnection(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.mu.Lock()
		known, available := p.known, p.available
		p.mu.Unlock()
		if known && !available {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("watchConnection returned before the watcher was ready: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for watchConnection initial query")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case err := <-done:
		t.Fatalf("watchConnection exited while its context was live: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watchConnection returned %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watchConnection did not stop after context cancellation")
	}
}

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

func acquireTestTrayWatcher(t *testing.T) *prop.Properties {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := dialTrayBus(ctx)
	if err != nil {
		t.Fatalf("dial test bus for watcher: %v", err)
	}
	props, err := prop.Export(conn, "/StatusNotifierWatcher", prop.Map{
		statusNotifierWatcherName: {"IsStatusNotifierHostRegistered": {Value: true, Emit: prop.EmitTrue}},
	})
	if err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	reply, err := conn.RequestName(statusNotifierWatcherName, dbus.NameFlagDoNotQueue)
	if err != nil {
		_ = conn.Close()
		t.Fatalf("request watcher name: %v", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		_ = conn.Close()
		t.Fatalf("request watcher name reply = %v, want primary owner", reply)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return props
}

func TestTrayWatcherLosingLastPanelSignalsWindowRestore(t *testing.T) {
	startTestTrayBus(t)
	props := acquireTestTrayWatcher(t)
	panel := func(registered bool) {
		props.SetMust(statusNotifierWatcherName, "IsStatusNotifierHostRegistered", registered)
	}
	panel(false)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if probeTrayHost(ctx) {
		t.Fatal("仅有 Watcher 时不能隐藏窗口")
	}
	panel(true)
	p := newTrayHostProbe(probeTrayHost)
	lost := make(chan struct{}, 1)
	p.onLost = func() { lost <- struct{}{} }
	stop, done := startTestTrayWatch(t, p, func() bool { return p.available })
	defer stop()
	w := &fakeLinuxLauncherWindow{visible: true}
	shell := &launcher.Shell{TrayAvailable: p.Available}
	installLinuxWindowControls(w, shell)
	shell.Minimize()
	if !w.hidden {
		t.Fatal("面板可用时没有隐藏到托盘")
	}
	panel(false)
	select {
	case <-lost:
		restoreAfterTrayLoss(w, shell)
		if !w.visible || !w.focused {
			t.Fatal("托盘面板退出后未恢复窗口")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("托盘丢失后未请求恢复窗口")
	}
	stop()
	<-done
}

func newFakeClockProbe(start time.Time) (*trayHostProbe, func(time.Duration), <-chan struct{}) {
	var nowMu sync.Mutex
	now := start
	called := make(chan struct{}, 8)
	p := newTrayHostProbe(func(context.Context) bool {
		select {
		case called <- struct{}{}:
		default:
		}
		return false
	})
	p.now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	p.timeout = time.Second
	p.refresh = 10 * time.Second
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}
	return p, advance, called
}

func assertNoTrayProbe(t *testing.T, called <-chan struct{}, context string) {
	t.Helper()
	select {
	case <-called:
		t.Fatalf("%s triggered an unnecessary probe", context)
	case <-time.After(100 * time.Millisecond):
	}
}

func startTestTrayWatch(t *testing.T, p *trayHostProbe, wait func() bool) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.watchConnection(ctx) }()
	waitForTrayProbe(t, p, wait)
	return cancel, done
}

func TestTrayHostWatchActiveTrueIgnoresTTLExpiry(t *testing.T) {
	startTestTrayBus(t)
	acquireTestTrayWatcher(t)
	p, advance, called := newFakeClockProbe(time.Unix(400, 0))
	cancel, done := startTestTrayWatch(t, p, func() bool { return p.known && p.available })
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("watchConnection returned %v", err)
			}
		case <-time.After(time.Second):
			t.Error("watchConnection did not stop")
		}
	}()
	advance(11 * time.Second)
	if !p.Available() {
		t.Fatal("authoritative watcher true expired after refresh TTL")
	}
	assertNoTrayProbe(t, called, "active watcher true")
}

func TestTrayHostWatchActiveFalseIgnoresTTLExpiryAndSkipsProbe(t *testing.T) {
	startTestTrayBus(t)
	p, advance, called := newFakeClockProbe(time.Unix(500, 0))
	cancel, done := startTestTrayWatch(t, p, func() bool { return p.known && !p.available })
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("watchConnection returned %v", err)
			}
		case <-time.After(time.Second):
			t.Error("watchConnection did not stop")
		}
	}()
	advance(11 * time.Second)
	if p.Available() {
		t.Fatal("active watcher false reported available")
	}
	assertNoTrayProbe(t, called, "active watcher false")
}

func TestTrayHostWatchDisconnectFallsBackToExpiringCache(t *testing.T) {
	startTestTrayBus(t)
	acquireTestTrayWatcher(t)
	p, advance, called := newFakeClockProbe(time.Unix(600, 0))
	cancel, done := startTestTrayWatch(t, p, func() bool { return p.known && p.available })
	advance(11 * time.Second)
	if !p.Available() {
		cancel()
		<-done
		t.Fatal("authoritative watcher true expired before disconnect")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watchConnection returned %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watchConnection did not stop after disconnection")
	}
	// Disconnect publishes conservative false immediately; while fresh it must
	// not start a background probe.
	if p.Available() {
		t.Fatal("disconnected watcher still reported available")
	}
	assertNoTrayProbe(t, called, "disconnected watcher fresh false")
	// After the fallback cache expires, the original probe behavior resumes.
	advance(11 * time.Second)
	if p.Available() {
		t.Fatal("expired fallback cache reported available")
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("expired fallback cache did not trigger a probe")
	}
}

func TestTrayHostWatchOldConnectionCannotClearNewActiveState(t *testing.T) {
	p, advance, called := newFakeClockProbe(time.Unix(700, 0))
	oldToken := p.startWatching(false)
	newToken := p.startWatching(true)
	// A reconnected watcher already became authoritative; the old connection's
	// late exit or stale signal must not clear or overwrite it.
	p.stopWatching(oldToken)
	p.notifyWatching(oldToken, false)
	advance(11 * time.Second)
	if !p.Available() {
		t.Fatal("old watcher exit cleared the new authoritative watcher")
	}
	assertNoTrayProbe(t, called, "new authoritative watcher after old exit")
	p.stopWatching(newToken)
	if p.Available() {
		t.Fatal("stopping the current watcher did not publish conservative false")
	}
	assertNoTrayProbe(t, called, "current watcher stop fresh false")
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
