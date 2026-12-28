// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package netcfg

import "testing"

func TestSystemProxyFromEnvironment(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	got := systemProxyFromEnv(env(map[string]string{
		"http_proxy":  "http://127.0.0.1:7890",
		"HTTPS_PROXY": "http://127.0.0.1:7891",
		"ALL_PROXY":   "socks5://127.0.0.1:7892",
		"NO_PROXY":    "localhost,.example.com,10.0.0.1",
	}))
	if !got.Enabled || got.Server != "http=http://127.0.0.1:7890;https=http://127.0.0.1:7891;socks=socks5://127.0.0.1:7892" {
		t.Fatalf("system proxy = %+v", got)
	}
	if systemRoute(got, mustRequest(t, "https://github.com/").URL) == nil {
		t.Fatal("https proxy not applied")
	}
	for _, target := range []string{"http://sub.example.com/", "http://10.0.0.1/", "http://localhost:8080/"} {
		if route := systemRoute(got, mustRequest(t, target).URL); route != nil {
			t.Fatalf("NO_PROXY target %s routed through %v", target, route)
		}
	}
	if got := systemProxyFromEnv(env(map[string]string{})); got != (SystemProxy{}) {
		t.Fatalf("empty environment = %+v", got)
	}
}
