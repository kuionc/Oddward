// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import "testing"

func TestLinuxPatchPressureSample(t *testing.T) {
	s := samplePatchPressure()
	if s.total == 0 || s.available == 0 || s.commit == 0 {
		t.Fatalf("incomplete memory pressure sample: %+v", s)
	}
	if s.cpu == 0 && s.idle == 0 {
		t.Fatalf("missing cpu pressure sample: %+v", s)
	}
	if class := patchStorageClass(t.TempDir()); class > patchNVMe {
		t.Fatalf("invalid storage class %d", class)
	}
	if relation := patchVolumeRelation(t.TempDir(), t.TempDir()); relation != "shared" && relation != "independent" && relation != "unknown" {
		t.Fatalf("invalid volume relation %q", relation)
	}
}
