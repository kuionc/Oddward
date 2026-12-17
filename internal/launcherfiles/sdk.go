// SPDX-License-Identifier: GPL-3.0-or-later

package launcherfiles

import (
	"context"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SDKPair holds both vendor checksums from one live product manifest. These
// MD5 values identify a release; they do not authenticate the binaries.
type SDKPair struct {
	Version          string
	Launcher, Bridge File
}

var (
	sdkVersion = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){3}(?:_[0-9]+)?$`)
	errSDKList = errors.New("launcher components: invalid SDK manifest")
)

// FetchSDKPair only reads metadata at the fixed official HTTPS origin. Do
// not accept a caller's mirror, local XML cache or redirects for discovery.
func FetchSDKPair(ctx context.Context) (SDKPair, error) {
	return fetchSDKPair(ctx, nil)
}

func fetchSDKPair(ctx context.Context, transport http.RoundTripper) (SDKPair, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ini, err := get(ctx, client, VersionURL, maxVersionBytes)
	if err != nil {
		return SDKPair{}, err
	}
	var list, release string
	for line := range strings.Lines(strings.TrimPrefix(string(ini), "\ufeff")) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		var dest *string
		switch strings.TrimSpace(key) {
		case "FileListURL":
			dest = &list
		case "Version":
			dest = &release
		default:
			continue
		}
		if *dest != "" || strings.TrimSpace(value) == "" {
			return SDKPair{}, errSDKList
		}
		*dest = strings.TrimSpace(value)
	}
	base := strings.TrimSuffix(VersionURL, "/Version.ini")
	version := strings.TrimSuffix(strings.TrimPrefix(list, base+"/"), "/AllFiles.xml")
	product, _, _ := strings.Cut(version, "_")
	if len(version) > 64 || !sdkVersion.MatchString(version) || list != base+"/"+version+"/AllFiles.xml" || (release != product && release != version) {
		return SDKPair{}, errSDKList
	}
	data, err := get(ctx, client, list, maxListBytes)
	if err != nil {
		return SDKPair{}, err
	}
	var doc manifestXML
	if xml.Unmarshal(data, &doc) != nil || len(doc.Product) != 1 || len(doc.URL) != 1 || doc.Product[0].Version != version || strings.TrimRight(doc.URL[0].Base, "/") != base {
		return SDKPair{}, errSDKList
	}
	pair := SDKPair{Version: version}
	for _, f := range doc.Files {
		var dest *File
		switch strings.ToLower(f.Path) {
		case "/ntegame.exe":
			dest = &pair.Launcher
		case "/wpgameclientsdk_64.dll":
			dest = &pair.Bridge
		default:
			continue
		}
		size, err := strconv.ParseInt(f.Size, 10, 64)
		if dest.Path != "" || err != nil || size <= 0 || len(f.Checksum) != 32 {
			return SDKPair{}, errSDKList
		}
		if _, err := hex.DecodeString(f.Checksum); err != nil {
			return SDKPair{}, errSDKList
		}
		*dest = File{Path: f.Path, Size: size, MD5: strings.ToLower(f.Checksum)}
	}
	if pair.Launcher.Path == "" || pair.Bridge.Path == "" {
		return SDKPair{}, errSDKList
	}
	return pair, nil
}
