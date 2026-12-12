// SPDX-License-Identifier: GPL-3.0-or-later

package weboverlay

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestProtocolRoundTripAndRedaction(t *testing.T) {
	frames := []Envelope{
		{
			Version: 1,
			Type:    "context",
			Context: &ContextData{
				GameProcessID:    4242,
				GameCreationTime: "133500000000000000",
				UID:              "secret-uid",
				Token:            "secret-token",
				UserInfoJSON:     []byte(`{"roleId":"r99"}`),
				SetupJSON:        []byte(`{"sdkVersion":"5.159.0"}`),
			},
		},
		{
			Version: 1,
			Type:    "open",
			Open: &OpenCommand{
				URL:        []byte("https://act.laohu.com/ev?ticket=secret-ticket"),
				ExtraJSON:  []byte(`{"percent":0.8}`),
				TypeJSON:   []byte(`{"type":"surveys"}`),
				Identifier: "uniwebviewid_1",
				WebView:    true,
			},
		},
		{
			Version: 1,
			Type:    "control",
			Control: &ControlCommand{
				Identifier: "uniwebviewid_1",
				Action:     4,
				Method:     "refresh",
				Params:     []byte(`{"v":1}`),
				SeqID:      3,
			},
		},
		{
			Version: 1,
			Type:    "js_response",
			JSResponse: &JSResponseCommand{
				CallbackID:  9,
				Identifier:  "uniwebviewid_1",
				HandlerName: "finished-surveys",
				Data:        []byte(`{"code":0}`),
			},
		},
		{
			Version: 1,
			Type:    "event",
			Event: &Event{
				Kind:        "js_call_game",
				ID:          9,
				Identifier:  "uniwebviewid_1",
				HandlerName: "finished-surveys",
				Data:        []byte(`{"secret":"payload"}`),
			},
		},
		{
			Version: 1,
			Type:    "event",
			Event: &Event{
				Kind: "open_external",
				URL:  []byte("https://act.laohu.com/ext?tok=secret-url"),
			},
		},
		{
			Version: 1,
			Type:    "window_bound",
			Event: &Event{
				Kind:       "embed_overlay",
				Window:     "100",
				GameWindow: "200",
				RequestID:  "1",
			},
		},
		{Version: 1, Type: "close"},
	}

	var buf bytes.Buffer
	for _, f := range frames {
		if err := WriteFrame(&buf, f); err != nil {
			t.Fatalf("WriteFrame(%s): %v", f.Type, err)
		}
	}
	for i, want := range frames {
		got, err := ReadFrame(&buf)
		if err != nil {
			t.Fatalf("ReadFrame[%d]: %v", i, err)
		}
		if got.Type != want.Type {
			t.Fatalf("[%d] type = %q, want %q", i, got.Type, want.Type)
		}
		for _, secret := range []string{"secret-uid", "secret-token", "secret-ticket", "secret-url"} {
			if strings.Contains(fmt.Sprintf("%+v", got.Context), secret) ||
				strings.Contains(fmt.Sprintf("%+v", got.Open), secret) ||
				strings.Contains(fmt.Sprintf("%+v", got.Event), secret) {
				t.Fatalf("[%d] formatted value leaked %q", i, secret)
			}
		}
		got.Zero()
	}
}

func TestProtocolRejectsIllegalFrames(t *testing.T) {
	bad := []Envelope{
		{Version: 2, Type: "close"},
		{Version: 1, Type: "open", Open: &OpenCommand{URL: []byte("file:///C:/Windows/win.ini")}},
		{Version: 1, Type: "event", Event: &Event{Kind: "open_external", URL: []byte("javascript:alert(1)")}},
		{Version: 1, Type: "event", Event: &Event{Kind: "ready", Window: "100"}},
		{Version: 1, Type: "context", Context: &ContextData{GameProcessID: 123}},
		{Version: 1, Type: "window_bound", Event: &Event{Kind: "ready"}},
	}
	var buf bytes.Buffer
	for i, f := range bad {
		if err := WriteFrame(&buf, f); err == nil {
			t.Errorf("bad[%d] (%s) unexpectedly accepted", i, f.Type)
		}
	}
}
