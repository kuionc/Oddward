// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux && (amd64 || arm64)

package desktopactivation

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

var gdkActivation struct {
	once sync.Once
	ok   bool

	displayGetDefault            func() uintptr
	waylandDisplayGetType        func() uintptr
	typeCheckInstanceIsA         func(instance, iface uintptr) uint32
	displayGetAppLaunchContext   func(display uintptr) uintptr
	appLaunchContextGetStartupID func(ctx, info, files uintptr) uintptr
	objectUnref                  func(object uintptr)
	free                         func(ptr uintptr)
}

func loadGDKActivation() bool {
	gdkActivation.once.Do(func() {
		gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		gio, err := purego.Dlopen("libgio-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if !bind(gtk, &gdkActivation.displayGetDefault, "gdk_display_get_default") ||
			!bind(gtk, &gdkActivation.waylandDisplayGetType, "gdk_wayland_display_get_type") ||
			!bind(gobject, &gdkActivation.typeCheckInstanceIsA, "g_type_check_instance_is_a") ||
			!bind(gtk, &gdkActivation.displayGetAppLaunchContext, "gdk_display_get_app_launch_context") ||
			!bind(gio, &gdkActivation.appLaunchContextGetStartupID, "g_app_launch_context_get_startup_notify_id") ||
			!bind(gobject, &gdkActivation.objectUnref, "g_object_unref") ||
			!bind(glib, &gdkActivation.free, "g_free") {
			return
		}
		gdkActivation.ok = true
	})
	return gdkActivation.ok
}

func bind(lib uintptr, fn any, name string) bool {
	sym, err := purego.Dlsym(lib, name)
	if err != nil || sym == 0 {
		return false
	}
	purego.RegisterFunc(fn, sym)
	return true
}

// Token asks the Wayland compositor for a fresh XDG activation token derived
// from the currently focused Oddward window. It returns "" when the app is not
// running, is not on Wayland, has no focused window or when the compositor is
// unavailable; callers then leave the focus decision to the compositor.
func Token() string {
	if !mygo.App.IsReady() {
		return ""
	}
	var token string
	mygo.RunOnMain(func() {
		if !mygo.App.IsActive() || !loadGDKActivation() {
			return
		}
		display := gdkActivation.displayGetDefault()
		if display == 0 || gdkActivation.typeCheckInstanceIsA(display, gdkActivation.waylandDisplayGetType()) == 0 {
			return
		}
		ctx := gdkActivation.displayGetAppLaunchContext(display)
		if ctx == 0 {
			return
		}
		defer gdkActivation.objectUnref(ctx)
		raw := gdkActivation.appLaunchContextGetStartupID(ctx, 0, 0)
		if raw == 0 {
			return
		}
		defer gdkActivation.free(raw)
		token = readCString(raw)
	})
	return normalizeToken(token)
}

func readCString(p uintptr) string {
	if p == 0 {
		return ""
	}
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	for n := 0; n <= maxTokenBytes; n++ {
		if *(*byte)(unsafe.Add(base, n)) == 0 {
			if n == 0 || n > maxTokenBytes {
				return ""
			}
			return string(unsafe.Slice((*byte)(base), n))
		}
	}
	return ""
}
