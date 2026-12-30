// SPDX-License-Identifier: GPL-3.0-or-later

package broker

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/cnlogin/launch"
)

func TestStartConnDisconnectAfterStartRequestIsUnobserved(t *testing.T) {
	a, b := net.Pipe()
	peerDone := make(chan error, 1)
	go func() {
		defer a.Close()
		f, err := readFrame(a)
		if err != nil {
			peerDone <- err
			return
		}
		if f.Kind != "start" || f.ID == 0 {
			peerDone <- errors.New("unexpected first frame")
			return
		}
		// The helper read the start request and disappeared before "started".
		peerDone <- nil
	}()
	c, err := StartConn(context.Background(), b, `C:\synthetic`)
	if c != nil || !errors.Is(err, ErrUnobserved) {
		t.Fatalf("StartConn = %v, %v; want ErrUnobserved", c, err)
	}
	select {
	case err := <-peerDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("peer did not exit")
	}
}

func TestClientRestoresKnownPatcherErrorsWithoutRawCode(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{"patcher_runtime", launch.ErrPatcherRuntime},
		{"patcher_config", launch.ErrPatcherConfig},
		{"files_missing", launch.ErrFilesMissing},
		{"unsupported_sdk", launch.ErrUnsupportedSDK},
	} {
		t.Run(tc.code, func(t *testing.T) {
			a, b := net.Pipe()
			done := make(chan error, 1)
			go func() {
				c, err := startClient(testContext(t), a, `C:\synthetic`)
				if c != nil {
					_ = c.Close()
				}
				done <- err
			}()
			request := getFrame(t, b)
			if request.Kind != "start" {
				t.Fatalf("first frame = %q, want start", request.Kind)
			}
			sendFrame(t, b, "reply", request.ID, replyPayload{ErrorCode: tc.code})
			_ = b.Close()
			err := <-done
			if !errors.Is(err, tc.want) {
				t.Fatalf("start error = %v, want %v", err, tc.want)
			}
		})
	}
}
