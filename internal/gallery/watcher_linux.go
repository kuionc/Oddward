// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gallery

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	watchNotifyMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MODIFY |
		unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_ATTRIB |
		unix.IN_CLOSE_WRITE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF

	watchBufferBytes   = 64 * 1024
	defaultDebounce    = 350 * time.Millisecond
	sleepCheckInterval = 30 * time.Second
	sleepJumpThreshold = 60 * time.Second
)

// WatchEventKind distinguishes file-level events from full reconcile triggers.
type WatchEventKind uint8

const (
	WatchFileChanged WatchEventKind = iota
	WatchFileRemoved
	WatchReconcileOverflow
	WatchReconcileWake
)

// WatchEvent is a debounced, coalesced notification delivered by Watcher.
type WatchEvent struct {
	Kind    WatchEventKind
	Root    string
	RelPath string
}

// WatcherOptions configures inotify directory watching.
type WatcherOptions struct {
	Debounce           time.Duration
	SleepCheckInterval time.Duration
	// Now overrides time.Now for deterministic sleep/resume wake testing.
	Now func() time.Time
}

// Watcher monitors one or more local directories via inotify, coalesces rapid
// write bursts and cleanly closes all descriptors on cancellation.
type Watcher struct {
	opts   WatcherOptions
	events chan WatchEvent
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// WatchRoot specifies one directory to watch and whether to include subtrees.
type WatchRoot struct {
	Path    string
	Subtree bool
}

// StartWatcher begins event-driven Linux directory watching on roots.
// Nonexistent or unsafe roots are skipped without failing the remaining roots.
func StartWatcher(parent context.Context, roots []WatchRoot, opts WatcherOptions) (*Watcher, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if opts.Debounce <= 0 {
		opts.Debounce = defaultDebounce
	}
	if opts.SleepCheckInterval <= 0 {
		opts.SleepCheckInterval = sleepCheckInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	ctx, cancel := context.WithCancel(parent)
	w := &Watcher{
		opts:   opts,
		events: make(chan WatchEvent, 128),
		cancel: cancel,
	}
	rawCh := make(chan WatchEvent, 256)
	seen := make(map[string]bool)

	for _, r := range roots {
		clean, err := checkLocalPath(ctx, r.Path, true, false)
		if err != nil {
			continue
		}
		if seen[clean] {
			continue
		}
		seen[clean] = true

		fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
		if err != nil {
			continue
		}
		watches := make(map[int32]string)
		if err := addLinuxWatchTree(ctx, fd, clean, r.Subtree, watches); err != nil {
			_ = unix.Close(fd)
			continue
		}
		if len(watches) == 0 {
			_ = unix.Close(fd)
			continue
		}
		w.wg.Add(1)
		go func(root string, subtree bool, fd int, watches map[int32]string) {
			defer w.wg.Done()
			runLinuxDirectoryWatch(ctx, root, subtree, fd, watches, rawCh)
		}(clean, r.Subtree, fd, watches)
	}

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		runLinuxWakeDetector(ctx, opts.SleepCheckInterval, opts.Now, rawCh)
	}()

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(w.events)
		runLinuxDebouncer(ctx, opts.Debounce, rawCh, w.events)
	}()

	return w, nil
}

// Events returns the channel of coalesced watch notifications. It closes once
// the watcher stops and all descriptors are released.
func (w *Watcher) Events() <-chan WatchEvent { return w.events }

// Close stops watching, cancels all pending inotify reads and waits for all
// goroutines to exit.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.cancel()
	w.wg.Wait()
}

func addLinuxWatchTree(ctx context.Context, fd int, root string, subtree bool, watches map[int32]string) error {
	add := func(dir string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		wd, err := unix.InotifyAddWatch(fd, dir, watchNotifyMask)
		if err != nil {
			return err
		}
		watches[int32(wd)] = dir
		return nil
	}
	if !subtree {
		return add(root)
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return filepath.SkipDir
		}
		clean, err := checkLocalPath(ctx, path, true, false)
		if err != nil {
			return filepath.SkipDir
		}
		_ = add(clean)
		return nil
	})
}

func runLinuxDirectoryWatch(ctx context.Context, root string, subtree bool, fd int, watches map[int32]string, out chan<- WatchEvent) {
	defer unix.Close(fd)
	buf := make([]byte, watchBufferBytes)
	for {
		if ctx.Err() != nil {
			return
		}
		pollFds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(pollFds, 100)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if n == 0 {
			continue
		}
		for {
			nr, rerr := unix.Read(fd, buf)
			if rerr != nil {
				if errors.Is(rerr, unix.EINTR) {
					continue
				}
				if errors.Is(rerr, unix.EAGAIN) || errors.Is(rerr, unix.EWOULDBLOCK) {
					break
				}
				return
			}
			if nr <= 0 {
				break
			}
			if !processLinuxInotify(ctx, root, subtree, fd, watches, buf[:nr], out) {
				return
			}
		}
	}
}

func processLinuxInotify(ctx context.Context, root string, subtree bool, fd int, watches map[int32]string, data []byte, out chan<- WatchEvent) bool {
	offset := 0
	for offset+unix.SizeofInotifyEvent <= len(data) {
		raw := (*unix.InotifyEvent)(unsafe.Pointer(&data[offset]))
		nameStart := offset + unix.SizeofInotifyEvent
		nameEnd := nameStart + int(raw.Len)
		if nameEnd > len(data) {
			break
		}
		nameBytes := data[nameStart:nameEnd]
		if i := bytes.IndexByte(nameBytes, 0); i >= 0 {
			nameBytes = nameBytes[:i]
		}
		name := string(nameBytes)
		offset = nameEnd

		if raw.Mask&unix.IN_Q_OVERFLOW != 0 {
			emitRaw(ctx, out, WatchEvent{Kind: WatchReconcileOverflow, Root: root})
			continue
		}
		if raw.Mask&unix.IN_IGNORED != 0 {
			delete(watches, int32(raw.Wd))
			continue
		}
		dir, ok := watches[int32(raw.Wd)]
		if !ok {
			continue
		}
		if raw.Mask&(unix.IN_DELETE_SELF|unix.IN_MOVE_SELF) != 0 {
			emitRaw(ctx, out, WatchEvent{Kind: WatchReconcileOverflow, Root: root})
			continue
		}
		if name == "" {
			continue
		}
		full := filepath.Join(dir, name)
		if raw.Mask&unix.IN_ISDIR != 0 && subtree && raw.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
			clean, err := checkLocalPath(ctx, full, true, false)
			if err == nil {
				_ = addLinuxWatchTree(ctx, fd, clean, true, watches)
				// Files may already have been created inside the new directory
				// before its watches were armed, so request a reconcile pass.
				emitRaw(ctx, out, WatchEvent{Kind: WatchReconcileOverflow, Root: root})
				continue
			}
		}
		rel, err := filepath.Rel(root, full)
		if err != nil || rel == "." {
			continue
		}
		normRel, err := NormalizeRelativePath(rel)
		if err != nil {
			continue
		}
		kind := WatchFileChanged
		if raw.Mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) != 0 {
			kind = WatchFileRemoved
		}
		emitRaw(ctx, out, WatchEvent{Kind: kind, Root: root, RelPath: normRel})
	}
	return true
}

func emitRaw(ctx context.Context, out chan<- WatchEvent, ev WatchEvent) {
	select {
	case out <- ev:
	case <-ctx.Done():
	}
}

func runLinuxWakeDetector(ctx context.Context, interval time.Duration, now func() time.Time, out chan<- WatchEvent) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastWall := now().UnixNano()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			curWall := now().UnixNano()
			wallDelta := time.Duration(curWall - lastWall)
			lastWall = curWall
			if wallDelta > interval+sleepJumpThreshold {
				emitRaw(ctx, out, WatchEvent{Kind: WatchReconcileWake})
			}
		}
	}
}

// runLinuxDebouncer merges bursts of rapid events for the same (root, relPath)
// key so a multi-write image flush only triggers a single scan after writes settle.
func runLinuxDebouncer(ctx context.Context, delay time.Duration, in <-chan WatchEvent, out chan<- WatchEvent) {
	type key struct {
		root, rel string
	}
	type pendingItem struct {
		ev       WatchEvent
		deadline time.Time
	}
	pending := make(map[key]pendingItem)
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()

	resetNext := func() {
		if len(pending) == 0 {
			return
		}
		var earliest time.Time
		for _, item := range pending {
			if earliest.IsZero() || item.deadline.Before(earliest) {
				earliest = item.deadline
			}
		}
		wait := time.Until(earliest)
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
	}

	send := func(ev WatchEvent) {
		select {
		case out <- ev:
		case <-ctx.Done():
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-in:
			if ev.Kind == WatchReconcileOverflow || ev.Kind == WatchReconcileWake {
				send(ev)
				continue
			}
			k := key{
				root: filepath.Clean(ev.Root),
				rel:  strings.ReplaceAll(ev.RelPath, `\`, "/"),
			}
			pending[k] = pendingItem{ev: ev, deadline: time.Now().Add(delay)}
			resetNext()
		case <-timer.C:
			now := time.Now()
			for k, item := range pending {
				if !now.Before(item.deadline) {
					delete(pending, k)
					send(item.ev)
				}
			}
			resetNext()
		}
	}
}
