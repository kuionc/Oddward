// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows || linux

package main

import (
	"reflect"
	"sync"
	"testing"
)

type fakeActivationWindow struct {
	mu        sync.Mutex
	events    []string
	destroyed bool
}

func (w *fakeActivationWindow) record(event string) {
	w.mu.Lock()
	w.events = append(w.events, event)
	w.mu.Unlock()
}

func (w *fakeActivationWindow) snapshot() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.events...)
}

func (w *fakeActivationWindow) Restore() { w.record("restore") }
func (w *fakeActivationWindow) Show()    { w.record("show") }
func (w *fakeActivationWindow) Focus()   { w.record("focus") }
func (w *fakeActivationWindow) IsDestroyed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.destroyed
}

func TestLauncherActivationShowsExistingWindow(t *testing.T) {
	c := newLauncherActivationController()
	w := &fakeActivationWindow{}
	c.Attach(w, func() { w.record("operated") })

	c.Activate()
	if got, want := w.snapshot(), []string{"operated", "restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("activation events = %v, want %v", got, want)
	}

	c.Activate()
	if got, want := w.snapshot(), []string{"operated", "restore", "show", "focus", "operated", "restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second activation events = %v, want %v", got, want)
	}
}

func TestLauncherActivationRestoresHiddenWindowInOrder(t *testing.T) {
	c := newLauncherActivationController()
	var events []string
	hidden := true
	w := &fakeActivationWindow{}
	c.Attach(w, func() {
		if !hidden {
			t.Fatal("WindowOperated called after window restore")
		}
		hidden = false
		events = append(events, "operated")
	})

	c.Activate()
	if hidden {
		t.Fatal("hidden state was not cleared")
	}
	got := append(events, w.snapshot()...)
	if want := []string{"operated", "restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hidden activation events = %v, want %v", got, want)
	}
}

func TestLauncherActivationBeforeWindowIsCreated(t *testing.T) {
	c := newLauncherActivationController()
	c.Activate()
	c.Attach(nil, nil)

	w := &fakeActivationWindow{}
	operated := 0
	c.Attach(w, func() { operated++ })
	if got, want := w.snapshot(), []string{"restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pending activation events = %v, want %v", got, want)
	}
	if operated != 1 {
		t.Fatalf("WindowOperated calls = %d, want 1", operated)
	}

	// A later attach without a pending request must not steal focus.
	second := &fakeActivationWindow{}
	c.Attach(second, nil)
	if got := second.snapshot(); len(got) != 0 {
		t.Fatalf("attach without pending request activated window: %v", got)
	}
}

func TestLauncherActivationIgnoresNilAndDestroyedWindow(t *testing.T) {
	c := newLauncherActivationController()
	c.Attach(nil, nil)
	c.Activate()
	c.Detach(nil)

	destroyed := &fakeActivationWindow{destroyed: true}
	operated := 0
	c.Attach(destroyed, func() { operated++ })
	c.Activate()
	if got := destroyed.snapshot(); len(got) != 0 || operated != 0 {
		t.Fatalf("destroyed window was activated: events=%v operated=%d", got, operated)
	}

	d := newLauncherActivationController()
	w := &fakeActivationWindow{}
	d.Attach(w, func() { operated++ })
	w.mu.Lock()
	w.destroyed = true
	w.mu.Unlock()
	d.Activate()
	if got := w.snapshot(); len(got) != 0 || operated != 0 {
		t.Fatalf("window destroyed after attach was activated: events=%v operated=%d", got, operated)
	}

	c2 := newLauncherActivationController()
	live := &fakeActivationWindow{}
	c2.Attach(live, nil)
	other := &fakeActivationWindow{}
	c2.Detach(other)
	c2.Activate()
	if got, want := live.snapshot(), []string{"restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("detaching another window cleared live window: %v, want %v", got, want)
	}

	c3 := newLauncherActivationController()
	closed := &fakeActivationWindow{}
	c3.Attach(closed, nil)
	c3.Detach(closed)
	c3.Activate()
	if got := closed.snapshot(); len(got) != 0 {
		t.Fatalf("activation after detach touched closed window: %v", got)
	}

	// A window attached after the closed one acts on the pending request and
	// never on the old pointer.
	replacement := &fakeActivationWindow{}
	c3.Attach(replacement, nil)
	if got, want := replacement.snapshot(), []string{"restore", "show", "focus"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("replacement window activation = %v, want %v", got, want)
	}
}

func TestLauncherActivationConcurrentAttachAndActivate(t *testing.T) {
	c := newLauncherActivationController()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			w := &fakeActivationWindow{}
			c.Attach(w, nil)
			c.Activate()
			c.Detach(w)
		}()
		go func() {
			defer wg.Done()
			c.Activate()
		}()
	}
	wg.Wait()
}
