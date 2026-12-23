// SPDX-License-Identifier: GPL-3.0-or-later
package launchsettings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloudWelcomePreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "radio.json")
	if err := os.WriteFile(path, []byte("{\"telemetry\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRadio(path)
	if err != nil || r.WelcomeVersion != "" || !r.Telemetry {
		t.Fatal("旧设置读取失败", err)
	}
	r.WelcomeVersion = "0.5.2-cloud.3"
	r.Telemetry = false
	if err := SaveRadio(path, r); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadRadio(path)
	if err != nil || saved.WelcomeVersion != r.WelcomeVersion || saved.Telemetry {
		t.Fatal("重新打开后丢失选择", err)
	}
}
