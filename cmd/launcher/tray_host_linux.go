// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	statusNotifierWatcherName = "org.kde.StatusNotifierWatcher"
	trayHostProbeTimeout      = 500 * time.Millisecond
	trayHostProbeRefresh      = 10 * time.Second
	trayHostWatchRetry        = time.Second
)

// trayHostProbe caches an off-thread D-Bus probe. UI callbacks only read the
// last known result so a stalled session bus can never block window close,
// minimize, or auto-hide. Until the first probe completes (or after an error),
// the host is reported unavailable and callers take the safe exit/visible path.
type trayHostProbe struct {
	mu         sync.Mutex
	known      bool
	available  bool
	checked    time.Time
	probing    bool
	generation uint64
	watching   bool
	watchToken uint64
	watchSeq   uint64
	probe      func(context.Context) bool
	onLost     func()
	timeout    time.Duration
	refresh    time.Duration
	now        func() time.Time
}

func newTrayHostProbe(probe func(context.Context) bool) *trayHostProbe {
	return &trayHostProbe{probe: probe, timeout: trayHostProbeTimeout, refresh: trayHostProbeRefresh, now: time.Now}
}

func (p *trayHostProbe) Available() bool {
	p.mu.Lock()
	// While the watcher connection is live after its initial query, the cache
	// is authoritative and updated by signal; TTL expiry does not make it stale.
	if p.watching {
		available := p.known && p.available
		p.mu.Unlock()
		return available
	}
	now := p.now()
	fresh := p.known && now.Sub(p.checked) < p.refresh
	if !fresh && !p.probing {
		p.startProbeLocked()
	}
	// An expired cached value is never trusted: while refreshing (or timed out)
	// callers get the conservative false path.
	available := fresh && p.available
	p.mu.Unlock()
	return available
}

// startProbeLocked launches a probe guarded by an outer timer. Some D-Bus
// connection phases ignore ctx, so the timer (not the inner probe) owns
// clearing probing and publishing the timeout result.
func (p *trayHostProbe) startProbeLocked() {
	p.probing = true
	p.generation++
	gen := p.generation
	timeout := p.timeout
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		result := make(chan bool, 1)
		go func() {
			result <- p.probe(ctx)
		}()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case ok := <-result:
			p.finishProbe(gen, ok)
		case <-timer.C:
			p.finishProbe(gen, false)
		}
	}()
}

func (p *trayHostProbe) finishProbe(gen uint64, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.generation || !p.probing {
		return
	}
	p.publishLocked(ok)
}

func (p *trayHostProbe) publishLocked(available bool) {
	if p.available && !available && p.onLost != nil {
		go p.onLost()
	}
	p.generation++
	p.probing = false
	p.known = true
	p.available = available
	p.checked = p.now()
}

// Notify publishes a watcher appearance/disappearance observed on D-Bus. It
// immediately replaces the cached value and invalidates any probe already in
// flight, so a slower stale result cannot overwrite the signal.
func (p *trayHostProbe) Notify(available bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.publishLocked(available)
}

// startWatching marks a live watcher connection with a completed initial query
// as authoritative. Each activation receives a token so an older connection
// exiting late cannot clear or overwrite a newer one.
func (p *trayHostProbe) startWatching(available bool) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.watchSeq++
	token := p.watchSeq
	p.watching = true
	p.watchToken = token
	p.publishLocked(available)
	return token
}

func (p *trayHostProbe) notifyWatching(token uint64, available bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.watching || p.watchToken != token {
		return
	}
	p.publishLocked(available)
}

// stopWatching drops authoritative state for the matching connection and
// publishes conservative false before falling back to probe/TTL behavior.
func (p *trayHostProbe) stopWatching(token uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.watching || p.watchToken != token {
		return
	}
	p.watching = false
	p.watchToken = 0
	p.publishLocked(false)
}

// connectionFailed publishes conservative false for a failed attempt unless a
// different live watcher connection is already authoritative.
func (p *trayHostProbe) connectionFailed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watching {
		return
	}
	p.publishLocked(false)
}

// dialTrayBus establishes an authenticated connection to the session bus. The
// context bounds only dialing and the Auth/Hello handshake; it deliberately does
// not become the connection's lifetime context because callers cancel it as
// soon as dialing succeeds. Callers own the returned connection and close it.
func dialTrayBus(ctx context.Context) (*dbus.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type dialResult struct {
		conn *dbus.Conn
		err  error
	}
	// Some transports ignore contexts while connecting. Use an unbuffered
	// handoff so a late connection that arrives after ctx cancellation is
	// closed instead of leaking.
	dialed := make(chan dialResult)
	go func() {
		conn, err := dbus.SessionBusPrivateNoAutoStartup()
		res := dialResult{conn: conn, err: err}
		select {
		case dialed <- res:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	var conn *dbus.Conn
	select {
	case res := <-dialed:
		if res.err != nil {
			return nil, res.err
		}
		conn = res.conn
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	handshake := make(chan error, 1)
	go func() {
		if err := conn.Auth(nil); err != nil {
			handshake <- err
			return
		}
		handshake <- conn.Hello()
	}()
	select {
	case err := <-handshake:
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	case <-ctx.Done():
		_ = conn.Close()
		return nil, ctx.Err()
	}
}

// 只有实际注册了托盘面板才能隐藏窗口。Watcher 可能早于面板启动，也可能一直驻留。
func probeTrayHost(ctx context.Context) bool {
	conn, err := dialTrayBus(ctx)
	if err != nil {
		return false
	}
	defer conn.Close()
	return trayPanelRegistered(ctx, conn)
}

func trayPanelRegistered(ctx context.Context, conn *dbus.Conn) bool {
	query, cancel := context.WithTimeout(ctx, trayHostProbeTimeout)
	defer cancel()
	watcher := conn.Object(statusNotifierWatcherName, "/StatusNotifierWatcher")
	var value dbus.Variant
	if err := watcher.CallWithContext(query, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart,
		statusNotifierWatcherName, "IsStatusNotifierHostRegistered").Store(&value); err != nil {
		return false
	}
	registered, _ := value.Value().(bool)
	return registered
}

func trayWatcherNameOwnerChanged(sig *dbus.Signal) (available, relevant bool) {
	if sig == nil || sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(sig.Body) != 3 {
		return false, false
	}
	name, okName := sig.Body[0].(string)
	_, okOld := sig.Body[1].(string)
	newOwner, okNew := sig.Body[2].(string)
	if !okName || !okOld || !okNew || name != statusNotifierWatcherName {
		return false, false
	}
	return newOwner != "", true
}

// watch follows NameOwnerChanged for the watcher name and pushes changes into
// the probe cache immediately. It reconnects with a bounded delay; callers run
// it off the UI thread and cancel it when the launcher exits.
func (p *trayHostProbe) watch(ctx context.Context, onLost func()) {
	p.mu.Lock()
	p.onLost = onLost
	p.mu.Unlock()
	for ctx.Err() == nil {
		if err := p.watchConnection(ctx); err != nil && ctx.Err() == nil {
			p.connectionFailed()
		}
		timer := time.NewTimer(trayHostWatchRetry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *trayHostProbe) watchConnection(ctx context.Context) error {
	dialCtx, cancelDial := context.WithTimeout(ctx, trayHostProbeTimeout)
	conn, err := dialTrayBus(dialCtx)
	cancelDial()
	if err != nil {
		return err
	}
	defer conn.Close()
	opts := []dbus.MatchOption{
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchArg(0, statusNotifierWatcherName),
	}
	matchCtx, cancelMatch := context.WithTimeout(ctx, trayHostProbeTimeout)
	err = conn.AddMatchSignalContext(matchCtx, opts...)
	cancelMatch()
	if err != nil {
		return err
	}
	defer func() {
		removeCtx, cancelRemove := context.WithTimeout(context.Background(), trayHostProbeTimeout)
		defer cancelRemove()
		_ = conn.RemoveMatchSignalContext(removeCtx, opts...)
	}()
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)

	token := p.startWatching(trayPanelRegistered(ctx, conn))
	defer p.stopWatching(token)
	// 部分桌面关闭最后一个面板时保留 Watcher 名称且没有注销信号。
	refresh := time.NewTicker(2 * time.Second)
	defer refresh.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-conn.Context().Done():
			return conn.Context().Err()
		case <-refresh.C:
			p.notifyWatching(token, trayPanelRegistered(ctx, conn))
		case sig, ok := <-signals:
			if !ok {
				return errors.New("tray host signal channel closed")
			}
			if available, relevant := trayWatcherNameOwnerChanged(sig); relevant {
				p.notifyWatching(token, available && trayPanelRegistered(ctx, conn))
			}
		}
	}
}

var trayHostProbeState = newTrayHostProbe(probeTrayHost)

// trayHostAvailable reports the cached availability of a tray host. Probes are
// refreshed in the background and never run synchronously on the UI thread.
func trayHostAvailable() bool {
	return trayHostProbeState.Available()
}
