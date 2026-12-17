// SPDX-License-Identifier: GPL-3.0-or-later
package launcherfiles

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type sdkTransport func(*http.Request) (*http.Response, error)

func (f sdkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOfficialSDKPair(t *testing.T) {
	const base = "https://yhcdn1.wmupd.com/hd/publish_ob/launcher"
	const list = base + "/1.0.7.1216_2/AllFiles.xml"
	const ini = "Version=1.0.7.1216\r\nFileListURL=" + list + "\r\n"
	const exe = "<File Path=\"/NTEGame.exe\" Size=\"11\" Checksum=\"aaaaaaaabbbbbbbbccccccccdddddddd\"/>"
	const dll = "<File Path=\"/WPGameClientSDK_64.dll\" Size=\"22\" Checksum=\"11111111222222223333333344444444\"/>"
	const xml = "<All_Files><ProductVersion Version=\"1.0.7.1216_2\"/><Url BaseUrl=\"" + base + "\"/>" + exe + dll + "</All_Files>"
	for _, tc := range []struct {
		name, version, body string
		redirect, ok        bool
	}{
		{"valid", ini, xml, false, true},
		{"http", strings.Replace(ini, "https:", "http:", 1), xml, false, false},
		{"other host", strings.Replace(ini, "wmupd.com", "wmupd.com.invalid", 1), xml, false, false},
		{"redirect", ini, xml, true, false},
		{"unrelated path", strings.Replace(ini, "1216_2", "../other", 1), xml, false, false},
		{"ambiguous version", ini + ini, xml, false, false},
		{"wrong version", ini, strings.Replace(xml, "1216_2", "1216_1", 1), false, false},
		{"wrong document", ini, strings.ReplaceAll(xml, "All_Files", "Other"), false, false},
		{"ambiguous product", ini, strings.Replace(xml, "<ProductVersion", "<ProductVersion Version=\"1.0.7.1102_1\"/><ProductVersion", 1), false, false},
		{"duplicate", ini, strings.Replace(xml, exe, exe+exe, 1), false, false},
		{"missing", ini, strings.Replace(xml, dll, "", 1), false, false},
		{"bad digest", ini, strings.Replace(xml, "aaaa", "zzzz", 1), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := fetchSDKPair(context.Background(), sdkTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				resp := &http.Response{Header: make(http.Header), StatusCode: 200}
				body := tc.version
				switch r.URL.String() {
				case VersionURL:
					if tc.redirect {
						resp.StatusCode = 302
						resp.Header.Set("Location", base+"/untrusted")
					}
				case list:
					body = tc.body
				default:
					t.Fatalf("request outside official pair: %s", r.URL)
				}
				resp.Body = io.NopCloser(strings.NewReader(body))
				return resp, nil
			}))
			if tc.ok != (err == nil) {
				t.Fatalf("pair=%+v err=%v", got, err)
			}
			if tc.ok && (calls != 2 || got.Launcher.Size != 11 || got.Bridge.Size != 22 || got.Version != "1.0.7.1216_2") {
				t.Fatalf("bad result: %+v", got)
			}
		})
	}
}
