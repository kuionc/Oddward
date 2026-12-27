// SPDX-License-Identifier: GPL-3.0-or-later

package launchsettings_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nerv-base/Oddward/internal/launchsettings"
)

func TestRadioDefaultsAndLegacyCompatibility(t *testing.T) {
	store, _, legacyPath := newStore(t)
	ctx := context.Background()
	legacy := mustLoad(t, store)
	legacy.UI.CloseToTray = false
	if err := store.Save(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	legacyBytes := readFile(t, legacyPath)
	path := filepath.Join(filepath.Dir(legacyPath), "radio-v1.json")

	got, err := launchsettings.LoadRadio(path)
	if want := (launchsettings.Radio{Brightness: 100}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadRadio() = %+v, %v; want %+v", got, err, want)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadRadio() created its optional file: %v", err)
	}
	if err := launchsettings.SaveRadio(path, launchsettings.Radio{HideNews: true}); err != nil {
		t.Fatal(err)
	}
	got, err = launchsettings.LoadRadio(path)
	if err != nil || got.Brightness != 100 || !got.HideNews || got.Telemetry {
		t.Fatalf("LoadRadio() after saving zero brightness = %+v, %v", got, err)
	}
	if err := launchsettings.SaveRadio(legacyPath, launchsettings.Radio{}); err == nil {
		t.Fatal("SaveRadio() accepted the legacy mirror as its destination")
	}
	requireFile(t, legacyPath, legacyBytes)
	requireSettings(t, legacy, mustLoad(t, store))
}

func TestRadioRoundTripPreservesUnknownValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "radio-v1.json")
	const future = `{"number":9007199254740993,"values":[null,"封面"]}`
	writeLegacy(t, path, []byte(`{"future":`+future+`,"Telemetry":true}`))
	got, err := launchsettings.LoadRadio(path)
	if err != nil || got.Telemetry {
		t.Fatalf("unrecognized key changed telemetry: %+v, %v", got, err)
	}
	want := launchsettings.Radio{
		HideOnLaunch: true, RestoreOnExit: true, Privacy: true,
		HideNews: true, HideTime: true, HideEnergy: true, PausePreload: true,
		Telemetry: true, Notifications: true, GameQuiet: true,
		Brightness: 20, GameLimitKiB: 8192, Cover: "未来封面", Rotation: "未来轮换",
		Favorites: []string{"安魂曲", "妮夏"},
	}
	if err := launchsettings.SaveRadio(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = launchsettings.LoadRadio(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadRadio() = %+v, %v; want %+v", got, err, want)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(readFile(t, path), &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["future"]) != future || string(fields["Telemetry"]) != "true" {
		t.Fatalf("unknown fields changed: %s, %s", fields["future"], fields["Telemetry"])
	}
}

func TestRadioCorruptionFailsClosed(t *testing.T) {
	for name, document := range map[string]string{
		"empty": "", "truncated": `{"telemetry":true,`, "not an object": `null`,
		"duplicate":          `{"telemetry":true,"telemetry":false}`,
		"trailing":           `{"telemetry":true}{}`,
		"invalid UTF-8":      "{\"telemetry\":true,\"future\":\"\xff\"}",
		"wrong type":         `{"telemetry":true,"privacy":"false"}`,
		"null boolean":       `{"telemetry":null}`,
		"invalid brightness": `{"telemetry":true,"brightness":101}`,
		"invalid limit":      `{"telemetry":true,"gameLimitKiB":-1}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "radio-v1.json")
			writeLegacy(t, path, []byte(document))
			got, err := launchsettings.LoadRadio(path)
			if err == nil || got.Telemetry || !got.Privacy {
				t.Fatalf("LoadRadio() = %+v, %v; want error with privacy enabled and telemetry disabled", got, err)
			}
			if err := launchsettings.SaveRadio(path, launchsettings.Radio{}); err == nil {
				t.Fatal("SaveRadio() accepted a damaged document")
			}
			requireFile(t, path, []byte(document))
		})
	}
}

func TestRadioRejectedSavePreservesPreviousPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "radio-v1.json")
	if err := launchsettings.SaveRadio(path, launchsettings.Radio{Brightness: 100, Favorites: []string{"妮夏"}}); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, path)
	if err := launchsettings.SaveRadio(path, launchsettings.Radio{Brightness: 19}); err == nil {
		t.Fatal("SaveRadio() accepted out-of-range brightness")
	}
	requireFile(t, path, before)
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected preference directory contents: %v, %v", entries, err)
	}
}
