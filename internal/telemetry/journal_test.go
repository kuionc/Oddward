// SPDX-License-Identifier: GPL-3.0-or-later
package telemetry

import (
	"strings"
	"testing"
	"time"
)

func TestCloudJournal(t *testing.T) {
	var j Journal
	now := time.Now()
	j.add(now.Add(-601*time.Second), "launcher start")
	j.Write([]byte("2026/12/22 00:00:00 unknown: token=SECRET"))
	j.Write([]byte("2026/12/22 00:00:00 background unavailable: timeout https://private?uid=987654321"))
	if got := j.Snapshot(2, 3); got != "T-000s background timeout\nT-000s D2.M3" {
		t.Fatal(got)
	}
	for i := 0; i < 510; i++ {
		j.Failure("download", "", "磁盘空间不足，路径 C:/Users/private")
	}
	entries := strings.Split(j.Snapshot(8, 3), "\n")
	if len(entries) != 500 || entries[0] != "T-000s download space" {
		t.Fatal(len(entries), entries[0])
	}
	j.Clear()
	if got := j.Snapshot(0, 3); got != "T-000s D0.M3" {
		t.Fatal(got)
	}
}
