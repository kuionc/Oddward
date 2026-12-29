// SPDX-License-Identifier: GPL-3.0-or-later

package broker

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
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
