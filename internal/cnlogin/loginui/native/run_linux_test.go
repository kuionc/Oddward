// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package native

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/loginui"
)

func TestRunRejectsUnknownOrExtraArguments(t *testing.T) {
	if handled, code := Run(nil); handled || code != 0 {
		t.Fatalf("Run(nil) = %v, %d; want false, 0", handled, code)
	}
	if handled, code := Run([]string{"--other"}); handled || code != 0 {
		t.Fatalf("Run(other) = %v, %d; want false, 0", handled, code)
	}
	if handled, code := Run([]string{loginui.Mode, "extra"}); !handled || code != 1 {
		t.Fatalf("Run(extra args) = %v, %d; want true, 1", handled, code)
	}
	if handled, code := Run([]string{loginui.Mode, loginui.Mode}); !handled || code != 1 {
		t.Fatalf("Run(duplicate role) = %v, %d; want true, 1", handled, code)
	}
}

func TestIsPipeDistinguishesPipesAndRegularFiles(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if !isPipe(r) || !isPipe(w) {
		t.Fatal("isPipe rejected an os.Pipe endpoint")
	}
	if isPipe(nil) {
		t.Fatal("isPipe accepted nil")
	}
	path := filepath.Join(t.TempDir(), "regular")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if isPipe(f) {
		t.Fatal("isPipe accepted a regular file")
	}
}
