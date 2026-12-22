// SPDX-License-Identifier: GPL-3.0-or-later

package state

import (
	"crypto/sha256"
	"encoding/hex"
)

// 本地偏好只保存账号的散列索引与上次越线状态。
type EnergyAlert struct {
	Key     string
	Percent int
	Below   bool
	Sample  int64
}

func energyKey(id string) string {
	if id == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(id))
	return hex.EncodeToString(digest[:])
}

func (m *Model) alertSlot(account string) *EnergyAlert {
	key := energyKey(account)
	if key == "" {
		return nil
	}
	var available *EnergyAlert
	for i := range m.Station.Alerts {
		a := &m.Station.Alerts[i]
		if a.Key == key {
			return a
		}
		if a.Key == "" {
			available = a
		}
	}
	return available
}

func (m *Model) EnergyThreshold() int {
	if a := m.alertSlot(m.CheckIn.AccountID); a != nil {
		return a.Percent
	}
	return 0
}

func (m *Model) configureEnergy(percent int) bool {
	c := m.CheckIn
	if !c.Linked || c.NeedsRelink || c.RoleID == "" || percent != 0 && percent != 80 && percent != 90 && percent != 100 {
		return false
	}
	a := m.alertSlot(c.AccountID)
	if a == nil || a.Percent == percent {
		return false
	}
	*a = EnergyAlert{}
	if percent > 0 {
		a.Key = energyKey(c.AccountID)
		a.Percent = percent
		a.observe(c)
	}
	return true
}

func (a *EnergyAlert) observe(c CheckInState) bool {
	r := c.Role
	if !c.Linked || c.NeedsRelink || c.RoleID == "" || c.RoleID != r.RoleID || r.StaminaMax <= 0 || r.Stamina < 0 || r.Stamina > r.StaminaMax || r.FetchedAt.IsZero() || r.FetchedAt.UnixNano() <= a.Sample {
		return false
	}
	a.Sample = r.FetchedAt.UnixNano()
	a.Below = float64(r.Stamina)*100 < float64(r.StaminaMax)*float64(a.Percent)
	return true
}

func (m *Model) energyCrossed(previous *Model) bool {
	if m.CheckIn.Role.FetchedAt == previous.CheckIn.Role.FetchedAt || m.CheckIn.StatusPhase != CheckStatusReady || m.CheckIn.AccountID != previous.CheckIn.AccountID {
		return false
	}
	a := m.alertSlot(m.CheckIn.AccountID)
	if a == nil || a.Percent == 0 {
		return false
	}
	before := previous.alertSlot(m.CheckIn.AccountID)
	return before != nil && before.Percent == a.Percent && before.Below && !a.Below && a.Sample > before.Sample
}
