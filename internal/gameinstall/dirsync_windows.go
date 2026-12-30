//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import "os"

// Windows keeps the existing Win32 transaction durability semantics.
func syncRootDirectory(*os.Root, string) error            { return nil }
func syncRootDirectories(*os.Root, map[string]bool) error { return nil }
func syncInstallParents(*os.Root, *txnJournal) error      { return nil }
func syncTxnBackupDirs(*os.Root, *txnJournal) error       { return nil }

// addSyncDirAncestors is shared with the metadata-plan writer; Windows
// directory syncing is a no-op above, so no entries need to be recorded.
func addSyncDirAncestors(map[string]bool, string) {}
