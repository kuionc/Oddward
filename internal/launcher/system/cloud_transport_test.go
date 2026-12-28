// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type cloudTransport struct {
	calls int
}

func (transport *cloudTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport.calls++
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"accepted":true}`))}, nil
}

func TestCloudFollowsLauncherNetwork(t *testing.T) {
	transport := &cloudTransport{}
	backend := NewTelemetry("https://localhost.invalid", "0.5.2-cloud.1", t.TempDir(), transport)
	if err := backend.Active(t.Context()); err != nil || transport.calls != 1 {
		t.Fatalf("未通过启动器的网络设置发送，调用次数 %d", transport.calls)
	}
}
