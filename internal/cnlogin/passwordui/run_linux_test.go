// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package passwordui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeHelper(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "helper.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunRejectsMalformedHelperInvocation(t *testing.T) {
	if handled, _ := Run(nil); handled {
		t.Fatal("Run(nil) claimed the main invocation")
	}
	if handled, _ := Run([]string{"--other"}); handled {
		t.Fatal("Run claimed an unrelated argument")
	}
	if handled, code := Run([]string{Mode, "extra"}); !handled || code != 1 {
		t.Fatalf("Run(extra) = %v, %d; want handled failure", handled, code)
	}
}

func TestRequestRoundTripAndPromptOverStdin(t *testing.T) {
	dir := t.TempDir()
	promptFile := filepath.Join(dir, "prompt.txt")
	script := writeHelper(t, `set -eu
test "$#" -eq 1 || exit 9
test "$1" = "--account-password-ui" || exit 9
cat > "$PROMPT_LOG"
printf '{"password":"s3cret-pass"}'
`)
	t.Setenv("PROMPT_LOG", promptFile)
	before := os.Environ()
	got, err := Request(context.Background(), script, "prompt line\nsecond line")
	if err != nil {
		t.Fatal(err)
	}
	if got != "s3cret-pass" {
		t.Fatalf("Request password = %q", got)
	}
	read, err := os.ReadFile(promptFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(read) != "prompt line\nsecond line" {
		t.Fatalf("helper stdin = %q", read)
	}
	for _, entry := range before {
		if strings.Contains(entry, "s3cret-pass") {
			t.Fatalf("password leaked into helper environment: %q", entry)
		}
	}
}

func TestRequestCancelAndInvalidOutput(t *testing.T) {
	ctx := context.Background()
	cancelled := writeHelper(t, `cat >/dev/null; exit 1`)
	if _, err := Request(ctx, cancelled, "prompt"); err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("cancelled helper = %v", err)
	}
	invalid := writeHelper(t, `cat >/dev/null; printf 'not json'`)
	if _, err := Request(ctx, invalid, "prompt"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("invalid helper output = %v", err)
	}
	empty := writeHelper(t, `cat >/dev/null; printf '{"password":""}'`)
	if _, err := Request(ctx, empty, "prompt"); err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("empty password = %v", err)
	}
	if _, err := Request(ctx, "", "prompt"); err == nil {
		t.Fatal("missing executable accepted")
	}
}

func TestLimitedBufferBoundsAndClears(t *testing.T) {
	var b limitedBuffer
	b.limit = 4
	if n, err := b.Write([]byte("abcd")); err != nil || n != 4 {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if _, err := b.Write([]byte("e")); err == nil {
		t.Fatal("overflow accepted")
	}
	if !bytes.Equal(b.Bytes(), []byte("abcd")) {
		t.Fatalf("buffer = %q", b.Bytes())
	}
	b.clear()
	if b.buf.Len() != 0 {
		t.Fatalf("clear left %q", b.buf.Bytes())
	}
}
