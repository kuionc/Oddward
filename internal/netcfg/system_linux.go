// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package netcfg

import (
	"net"
	"os"
	"strings"
)

// ReadSystemProxy reads the conventional proxy environment variables. PAC
// scripts and system settings services are not queried; missing variables
// read as no proxy.
func ReadSystemProxy() SystemProxy {
	return systemProxyFromEnv(os.Getenv)
}

func systemProxyFromEnv(getenv func(string) string) SystemProxy {
	httpProxy := firstEnv(getenv, "http_proxy", "HTTP_PROXY")
	httpsProxy := firstEnv(getenv, "https_proxy", "HTTPS_PROXY")
	allProxy := firstEnv(getenv, "all_proxy", "ALL_PROXY")
	noProxy := firstEnv(getenv, "no_proxy", "NO_PROXY")
	parts := make([]string, 0, 3)
	if httpProxy != "" {
		parts = append(parts, "http="+httpProxy)
	}
	if httpsProxy != "" {
		parts = append(parts, "https="+httpsProxy)
	}
	if allProxy != "" {
		if strings.Contains(strings.ToLower(allProxy), "socks") {
			parts = append(parts, "socks="+allProxy)
		} else {
			parts = append(parts, "="+allProxy)
		}
	}
	if len(parts) == 0 {
		return SystemProxy{}
	}
	return SystemProxy{Enabled: true, Server: strings.Join(parts, ";"), Override: linuxNoProxyOverride(noProxy)}
}

func firstEnv(getenv func(string) string, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

func linuxNoProxyOverride(raw string) string {
	var rules []string
	seen := map[string]bool{}
	add := func(rule string) {
		rule = strings.ToLower(strings.TrimSpace(rule))
		if rule == "" || seen[rule] {
			return
		}
		seen[rule] = true
		rules = append(rules, rule)
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == "*" {
			add("*")
			continue
		}
		entry = strings.TrimPrefix(entry, ".")
		if strings.Contains(entry, ":") || net.ParseIP(entry) != nil {
			add(entry)
			continue
		}
		add(entry)
		add("*." + entry)
	}
	return strings.Join(rules, ";")
}
