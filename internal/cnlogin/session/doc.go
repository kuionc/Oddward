// SPDX-License-Identifier: GPL-3.0-or-later

// Package session drives one native CN login attempt from game start to
// identity delivery.
//
// A platform implementation owns the SDK IPC host and the game process, then
// starts a Session with them. The session turns the isolated login window into
// a delivered game identity. It never persists a password and never delivers an
// identity before the pre-login checks allowed it (see laohu.Admission).
//
// The login state machine is platform-independent: Host, Game, UI and Accounts
// are interfaces, so the whole flow runs in tests with fakes. Windows wiring
// lives in plan_windows.go and wiring_windows.go.
package session
