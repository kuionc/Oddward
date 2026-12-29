// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import "github.com/godbus/dbus/v5"

const statusNotifierWatcherName = "org.kde.StatusNotifierWatcher"

// trayHostAvailable reports whether a StatusNotifierWatcher currently owns
// the session bus name. A panel can start or restart later; MyGo registers
// the item when the watcher appears, so this is checked when hiding matters.
func trayHostAvailable() bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	var owned bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, statusNotifierWatcherName).Store(&owned); err != nil {
		return false
	}
	return owned
}
