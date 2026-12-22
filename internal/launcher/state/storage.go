// SPDX-License-Identifier: GPL-3.0-or-later

package state

// StorageCacheKind identifies one independently clearable launcher cache group.
type StorageCacheKind uint8

const (
	StorageCacheMedia StorageCacheKind = iota
	StorageCacheGallery
	StorageCacheIcons
	StorageCacheNews
	StorageCacheLogs
	// StorageCacheKinds is the number of individual clearable cache groups.
	StorageCacheKinds
	// StorageCacheAll clears every clearable cache group in one action.
	StorageCacheAll
)

// Valid reports whether k addresses one individual cache group.
func (k StorageCacheKind) Valid() bool { return k < StorageCacheKinds }

// ValidTarget reports whether k addresses an individual cache group or all caches.
func (k StorageCacheKind) ValidTarget() bool { return k < StorageCacheKinds || k == StorageCacheAll }

// StoragePhase is the lifecycle state of launcher storage scanning and cache clearing.
type StoragePhase uint8

const (
	StorageIdle StoragePhase = iota
	StorageScanning
	StorageReady
	StorageClearing
	StorageFailed
)

const (
	StorageScanRequested EventKind = 500 + iota
	StorageScanned
	StorageScanFailed
	StorageClearRequested
	StorageCleared
	StorageClearFailed
	StoragePreviewClear
	StorageCancelClear
	StorageConfirmClear
)

const (
	EffectStorageScan EffectKind = 500 + iota
	EffectStorageClear
)

// StorageUsage holds real measured byte counts across Oddward's launcher-owned
// directories. Fixed-size arrays keep Model comparable.
type StorageUsage struct {
	CoreBytes  int64
	OtherBytes int64
	CacheBytes [StorageCacheKinds]int64
	CacheFiles [StorageCacheKinds]int
}

// TotalCacheBytes returns the sum of all clearable cache bytes.
func (u StorageUsage) TotalCacheBytes() int64 {
	var total int64
	for _, b := range u.CacheBytes {
		if b > 0 {
			total += b
		}
	}
	return total
}

// TotalBytes returns the total launcher data footprint (protected + other + caches).
func (u StorageUsage) TotalBytes() int64 {
	total := u.TotalCacheBytes()
	if u.CoreBytes > 0 {
		total += u.CoreBytes
	}
	if u.OtherBytes > 0 {
		total += u.OtherBytes
	}
	return total
}

// ClearableBytes reports the current clearable size for target kind.
func (u StorageUsage) ClearableBytes(kind StorageCacheKind) int64 {
	if kind == StorageCacheAll {
		return u.TotalCacheBytes()
	}
	if kind.Valid() && u.CacheBytes[kind] > 0 {
		return u.CacheBytes[kind]
	}
	return 0
}

// StorageState tracks the Settings -> Files storage breakdown and cache clearing.
type StorageState struct {
	Confirming   bool
	PendingKind  StorageCacheKind
	Phase        StoragePhase
	Loaded       bool
	Token        uint64
	Usage        StorageUsage
	ClearingKind StorageCacheKind
	LastCleared  int64
	ClearedOnce  bool
	Error        string
}

// StoragePayload carries scan/clear results from the shell into the pure reducer.
type StoragePayload struct {
	Kind       StorageCacheKind
	Usage      StorageUsage
	FreedBytes int64
	HasUsage   bool
}

func reduceStorage(m Model, e Event) (Model, []Effect, bool) {
	if m.Closed {
		return m, nil, false
	}
	s := &m.Storage
	switch e.Kind {
	case StorageScanRequested:
		if s.Phase == StorageScanning || s.Phase == StorageClearing {
			return m, nil, true
		}
		s.Token++
		s.Phase = StorageScanning
		s.ClearedOnce = false
		s.LastCleared = 0
		s.Error = ""
		return m, []Effect{{Kind: EffectStorageScan, Token: s.Token}}, true
	case StorageScanned:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Phase = StorageReady
		s.Loaded = true
		s.Usage = e.Storage.Usage
		s.Error = ""
		return m, nil, true
	case StorageScanFailed:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Phase = StorageFailed
		s.Error = e.Message
		return m, nil, true
	case StoragePreviewClear:
		if m.Page == LauncherSettings && m.SettingsSection == SettingsFiles && m.Overlay == NoOverlay && !s.Confirming && s.Phase != StorageScanning && s.Phase != StorageClearing && s.Loaded && s.Usage.ClearableBytes(e.Storage.Kind) > 0 {
			s.Confirming = true
			s.PendingKind = e.Storage.Kind
		}
		return m, nil, true
	case StorageCancelClear:
		s.Confirming = false
		s.PendingKind = 0
		return m, nil, true
	case StorageConfirmClear:
		if !s.Confirming {
			return m, nil, true
		}
		kind := s.PendingKind
		s.Confirming = false
		s.PendingKind = 0
		if m.Page != LauncherSettings || m.SettingsSection != SettingsFiles || m.Overlay != NoOverlay {
			return m, nil, true
		}
		return reduceStorage(m, Event{Kind: StorageClearRequested, Storage: StoragePayload{Kind: kind}})
	case StorageClearRequested:
		if s.Phase == StorageScanning || s.Phase == StorageClearing {
			return m, nil, true
		}
		kind := e.Storage.Kind
		if !kind.ValidTarget() {
			return m, nil, true
		}
		if s.Loaded && s.Usage.ClearableBytes(kind) <= 0 {
			return m, nil, true
		}
		s.Token++
		s.Phase = StorageClearing
		s.ClearingKind = kind
		s.Error = ""
		return m, []Effect{{Kind: EffectStorageClear, Token: s.Token, StorageKind: kind}}, true
	case StorageCleared:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Phase = StorageReady
		s.Loaded = true
		s.Usage = e.Storage.Usage
		s.LastCleared = max(e.Storage.FreedBytes, 0)
		s.ClearedOnce = true
		s.Error = ""
		return m, nil, true
	case StorageClearFailed:
		if e.Token == 0 || e.Token != s.Token {
			return m, nil, true
		}
		s.Phase = StorageFailed
		if e.Storage.HasUsage {
			s.Loaded = true
			s.Usage = e.Storage.Usage
		}
		s.Error = e.Message
		return m, nil, true
	}
	return m, nil, false
}
