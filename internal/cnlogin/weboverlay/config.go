// SPDX-License-Identifier: GPL-3.0-or-later

package weboverlay

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
)

// Layout captures the official WebPageInGameController sizing, chrome and
// security rules decoded from op 0x77 / op 0x10 / op 0x27 and URL query keys.
type Layout struct {
	Frameless       bool
	Transparent     bool
	ShowTopBar      bool
	UseHeader       bool
	CanTouchOutside bool
	BackBtn         bool
	ForwardBtn      bool
	RefreshBtn      bool
	BrowserBtn      bool
	ShowCloseBtn    bool
	Title           string
	BarBgColor      string
	WebBgColor      string
	AllowEsc        bool
	OpenExternal    bool
	IsSurvey        bool
	IsLiveShow      bool
	Percent         float64
	Ratio           float64
	HasCustomRect   bool
	CustomX         int32
	CustomY         int32
	CustomW         int32
	CustomH         int32
}

// NeedsChromeContainer reports whether this activity should be hosted inside
// the native MyGo GameCoverWnd chrome frame (dimmed backdrop, optional 35 px
// titlebar, loading & error panels) rather than a bare transparent full-client
// WebView2 overlay.
func (l Layout) NeedsChromeContainer() bool {
	return l.ShowTopBar || l.ShowCloseBtn || l.HasCustomRect || l.Percent > 0.01
}

type barStyleConfig struct {
	BarState     string `json:"barState"`
	BackState    string `json:"backState"`
	ForwardState string `json:"forwardState"`
	RefreshState string `json:"refreshState"`
	BrowserState string `json:"browserState"`
	BgColor      string `json:"bgColor"`
	UseHeader    any    `json:"useheader"`
	Title        struct {
		Title string `json:"title"`
	} `json:"title"`
}

func applyBarStyle(layout *Layout, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	switch raw {
	case "0":
		layout.ShowTopBar = false
		return
	case "1":
		layout.ShowTopBar = true
		layout.BackBtn = true
		layout.ForwardBtn = true
		layout.RefreshBtn = false
		layout.BrowserBtn = false
		return
	case "2":
		layout.ShowTopBar = true
		layout.BackBtn = false
		layout.ForwardBtn = false
		layout.RefreshBtn = false
		layout.BrowserBtn = false
		return
	}
	var decoded []byte
	candidates := []string{raw}
	if strings.Contains(raw, " ") {
		candidates = append(candidates, strings.ReplaceAll(raw, " ", "+"))
	}
	for _, cand := range candidates {
		for _, enc := range []*base64.Encoding{
			base64.StdEncoding,
			base64.RawStdEncoding,
			base64.URLEncoding,
			base64.RawURLEncoding,
		} {
			if b, err := enc.DecodeString(cand); err == nil && json.Valid(b) {
				decoded = b
				break
			}
		}
		if len(decoded) > 0 {
			break
		}
	}
	if len(decoded) == 0 && json.Valid([]byte(raw)) {
		decoded = []byte(raw)
	}
	if len(decoded) == 0 {
		return
	}
	var cfg barStyleConfig
	if json.Unmarshal(decoded, &cfg) != nil {
		return
	}
	if cfg.BarState == "1" {
		layout.ShowTopBar = true
	} else if cfg.BarState == "0" {
		layout.ShowTopBar = false
	}
	if cfg.BackState != "" {
		layout.BackBtn = cfg.BackState == "1"
	}
	if cfg.ForwardState != "" {
		layout.ForwardBtn = cfg.ForwardState == "1"
	}
	if cfg.RefreshState != "" {
		layout.RefreshBtn = cfg.RefreshState == "1"
	}
	if cfg.BrowserState != "" {
		layout.BrowserBtn = cfg.BrowserState == "1"
	}
	if isTruthyExtra(cfg.UseHeader) {
		layout.UseHeader = true
	}
	if c := normalizeHexColor(cfg.BgColor); c != "" {
		layout.BarBgColor = c
	}
	if t := strings.TrimSpace(cfg.Title.Title); t != "" {
		if len(t) > 128 {
			t = t[:128]
		}
		layout.Title = t
	}
}

func parsePercent(v any) (float64, bool) {
	f, ok := parseFloat(v)
	if !ok {
		return 0, false
	}
	if f > 1 {
		f /= 100
	}
	if f <= 0 {
		return 0, false
	}
	if f > 1 {
		f = 1
	}
	return f, true
}

func parseFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func parseInt32(v any) (int32, bool) {
	f, ok := parseFloat(v)
	if !ok {
		return 0, false
	}
	return int32(f), true
}

func normalizeHexColor(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 && len(s) != 8 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return ""
		}
	}
	return "#" + strings.ToUpper(s)
}

// ParseHexColor parses #RRGGBB or #AARRGGBB (with or without leading #).
func ParseHexColor(s string) (r, g, b, a uint8, ok bool) {
	norm := normalizeHexColor(s)
	if norm == "" {
		return 0, 0, 0, 0, false
	}
	hx := norm[1:]
	if len(hx) == 6 {
		rv, _ := strconv.ParseUint(hx[0:2], 16, 8)
		gv, _ := strconv.ParseUint(hx[2:4], 16, 8)
		bv, _ := strconv.ParseUint(hx[4:6], 16, 8)
		return uint8(rv), uint8(gv), uint8(bv), 0xFF, true
	}
	av, _ := strconv.ParseUint(hx[0:2], 16, 8)
	rv, _ := strconv.ParseUint(hx[2:4], 16, 8)
	gv, _ := strconv.ParseUint(hx[4:6], 16, 8)
	bv, _ := strconv.ParseUint(hx[6:8], 16, 8)
	return uint8(rv), uint8(gv), uint8(bv), uint8(av), true
}

func unmarshalMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil
	}
	return obj
}

func jsonScalarToString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		if math.Trunc(x) == x && !math.IsInf(x, 0) && !math.IsNaN(x) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func mapFieldStr(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s := jsonScalarToString(v); s != "" {
				return s
			}
		}
	}
	return ""
}

// ParseLayout computes overlay window layout and chrome flags from a decoded
// game webview/openURL request.
func ParseLayout(req cnproto.OpenURLRequest) Layout {
	layout := Layout{
		Frameless:    true,
		AllowEsc:     true,
		ShowTopBar:   req.ShowTopBar,
		OpenExternal: req.OpenInSystemBrowser,
	}
	explicitBarStyle := false
	rawURL := string(req.URL)
	if strings.Contains(rawURL, "CustomerForSDK") {
		layout.ShowTopBar = true
	}

	if u, err := url.Parse(rawURL); err == nil {
		q := u.Query()
		bs := q.Get("barStyle")
		if bs == "" {
			bs = q.Get("externalBarStyle")
		}
		if bs != "" {
			explicitBarStyle = true
			applyBarStyle(&layout, bs)
		}
		if q.Get("barState") == "1" {
			explicitBarStyle = true
			layout.ShowTopBar = true
		} else if q.Get("barState") == "0" {
			explicitBarStyle = true
			layout.ShowTopBar = false
		}
		if q.Get("showCloseButton") == "1" {
			layout.ShowCloseBtn = true
		}
		if q.Get("esc") == "0" {
			layout.AllowEsc = false
		}
		if c := normalizeHexColor(q.Get("webBgColor")); c != "" {
			layout.WebBgColor = c
		}
	}

	if obj := unmarshalMap(req.TypeJSON); obj != nil {
		if t := strings.ToLower(strings.TrimSpace(jsonScalarToString(obj["type"]))); t != "" {
			switch t {
			case "surveys":
				layout.IsSurvey = true
			case "liveshow":
				layout.IsLiveShow = true
			}
		}
		if isTruthyExtra(obj["isSurvey"]) {
			layout.IsSurvey = true
		}
		if p, ok := parsePercent(obj["screenPercent"]); ok {
			layout.Percent = p
		}
	}

	if obj := unmarshalMap(req.ExtraJSON); obj != nil {
		if v, ok := obj["deeplink"]; ok && isTruthyExtra(v) {
			layout.OpenExternal = true
		}
		if isTruthyExtra(obj["isSurvey"]) {
			layout.IsSurvey = true
		}
		if isTruthyExtra(obj["canTouchOutside"]) {
			layout.CanTouchOutside = true
		}
		if p, ok := parsePercent(obj["percent"]); ok {
			layout.Percent = p
		} else if _, hasPercent := obj["percent"]; hasPercent && layout.Percent == 0 {
			layout.Percent = 0.8
		}
		if r, ok := parseFloat(obj["ratio"]); ok && r > 0.01 {
			layout.Ratio = r
		}
		w, hasW := parseInt32(obj["width"])
		h, hasH := parseInt32(obj["height"])
		if hasW && hasH && w > 0 && h > 0 {
			x, _ := parseInt32(obj["x"])
			y, _ := parseInt32(obj["y"])
			layout.HasCustomRect = true
			layout.CustomX, layout.CustomY, layout.CustomW, layout.CustomH = x, y, w, h
		}
		if bs := jsonScalarToString(obj["barStyle"]); bs != "" {
			explicitBarStyle = true
			applyBarStyle(&layout, bs)
		}
		if tb, ok := obj["titlebar"].(bool); ok && tb && !explicitBarStyle {
			layout.ShowTopBar = true
			layout.BackBtn = true
			layout.ForwardBtn = true
			layout.RefreshBtn = true
			layout.BrowserBtn = true
		}
		if layout.WebBgColor == "" {
			if c := jsonScalarToString(obj["bgColorHex"]); c != "" {
				layout.WebBgColor = normalizeHexColor(c)
			}
		}
	}

	// Official WebPageInGameController::setConfigInfo / setUrl defaults:
	// - Surveys show the 35 px framed chrome at 80% screenPercent unless overridden.
	// - protocolList.html & douliu.wanmei.com enable Back/Forward/Refresh.
	if layout.IsSurvey {
		if !explicitBarStyle {
			layout.ShowTopBar = true
			layout.RefreshBtn = true
		}
		if layout.Percent <= 0.01 && !layout.HasCustomRect {
			layout.Percent = 0.8
		}
	}
	if strings.Contains(rawURL, "protocolList.html") || strings.Contains(rawURL, "douliu.wanmei.com") {
		if !explicitBarStyle {
			layout.ShowTopBar = true
		}
		layout.BackBtn = true
		layout.ForwardBtn = true
		layout.RefreshBtn = true
	}

	if req.ShowTopBar && !explicitBarStyle {
		layout.ShowTopBar = true
		layout.BackBtn = true
		layout.ForwardBtn = true
		layout.RefreshBtn = true
		layout.BrowserBtn = true
	}

	layout.Frameless = !layout.ShowTopBar
	if layout.Frameless {
		if layout.WebBgColor == "" {
			layout.Transparent = true
		} else if _, _, _, a, ok := ParseHexColor(layout.WebBgColor); ok && a < 0xFF {
			layout.Transparent = true
		}
	}
	return layout
}

func isTruthyExtra(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s != "" && s != "0" && s != "false" && s != "null"
	default:
		return true
	}
}

func clampInt32(v, lo, hi int32) int32 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ComputeRect resolves the overlay rectangle relative to the game client area
// (width gameW, height gameH) in physical pixels.
func ComputeRect(layout Layout, gameW, gameH int32) (x, y, w, h int32) {
	if gameW <= 0 || gameH <= 0 {
		return 0, 0, 0, 0
	}
	if layout.HasCustomRect {
		minW := min(int32(120), gameW)
		minH := min(int32(90), gameH)
		w = clampInt32(layout.CustomW, minW, gameW)
		h = clampInt32(layout.CustomH, minH, gameH)
		x = clampInt32(layout.CustomX, 0, gameW-w)
		y = clampInt32(layout.CustomY, 0, gameH-h)
		return x, y, w, h
	}
	if layout.ShowTopBar {
		minW := min(int32(320), gameW)
		minH := min(int32(240), gameH)
		if layout.Percent > 0.01 && layout.Percent <= 1.0 {
			w = int32(float64(gameW) * layout.Percent)
			h = int32(float64(gameH) * layout.Percent)
		} else {
			w = gameW - 400
			h = gameH - 100
		}
		w = clampInt32(w, minW, gameW)
		h = clampInt32(h, minH, gameH)
		return (gameW - w) / 2, (gameH - h) / 2, w, h
	}
	if layout.Percent <= 0.01 {
		w, h = gameW, gameH
	} else {
		p := layout.Percent
		if p < 0.1 {
			p = 0.1
		}
		if p > 1.0 {
			p = 1.0
		}
		w = int32(float64(gameW) * p)
		h = int32(float64(gameH) * p)
		if layout.Ratio > 0.01 {
			h = int32(float64(w) / layout.Ratio)
			if h > gameH {
				h = gameH
				w = int32(float64(h) * layout.Ratio)
			}
		}
	}
	if layout.IsLiveShow {
		if w > 864 {
			w = 864
		}
		if h > 486 {
			h = 486
		}
	}
	minW := min(int32(240), gameW)
	minH := min(int32(160), gameH)
	w = clampInt32(w, minW, gameW)
	h = clampInt32(h, minH, gameH)
	return (gameW - w) / 2, (gameH - h) / 2, w, h
}

var trustedDomainSuffixes = []string{
	"laohu.com",
	"laohu.cn",
	"wanmei.com",
	"pwrd.com",
	"perfectworld.com",
	"wmupd.com",
	"173.com",
}

func matchesHostOrSubdomain(host, domain string) bool {
	return strings.EqualFold(host, domain) || strings.HasSuffix(strings.ToLower(host), "."+domain)
}

// IsOriginTrusted reports whether pageURL is authorized to read sensitive
// session/device info or dispatch custom op 0x8D calls to the game. Only the
// exact initial op 0x77 origin or official HTTPS Perfect World / Laohu domains
// pass.
func IsOriginTrusted(pageURL, initialURL string) bool {
	u, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if scheme == "https" {
		for _, suffix := range trustedDomainSuffixes {
			if matchesHostOrSubdomain(host, suffix) {
				return true
			}
		}
	}
	if initU, err := url.Parse(strings.TrimSpace(initialURL)); err == nil {
		initScheme := strings.ToLower(initU.Scheme)
		if (initScheme == "http" || initScheme == "https") && initU.Hostname() != "" {
			if scheme == initScheme && strings.EqualFold(u.Host, initU.Host) {
				return true
			}
		}
	}
	return false
}

// IsCloseURL detects official in-page close navigation sentinels used by
// Perfect World / Laohu activity and payment pages.
func IsCloseURL(rawURL string) bool {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return false
	}
	if strings.Contains(s, "close.click") ||
		strings.Contains(s, "goods.close") ||
		strings.Contains(s, "localhost.com//qqpayclose") {
		return true
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Hostname(), "onClose") {
		return true
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == "onClose" {
			return true
		}
	}
	return false
}

// AugmentActivityURL applies official NTEGame.exe URL augmentation rules:
//   - Surveys (typeJson.type=="surveys" or extraJson.isSurvey): appends
//     uid=<uid>&roleid=<roleId>&serverid=<serverId> and optional
//     &roleSign=md5(suffix+extraJson.signature).
//   - CustomerForSDK: ensures barStyle=2 and appends standard CN auth query
//     parameters (uid, token, roleid, roleName, serverid, ndid, ostype, lang,
//     appid, currentCountry).
//   - All other URLs are returned untouched.
func AugmentActivityURL(rawURL string, extraJSON, typeJSON []byte, ctx ContextData) string {
	userInfo := unmarshalMap(ctx.UserInfoJSON)
	setupInfo := unmarshalMap(ctx.SetupJSON)
	extraInfo := unmarshalMap(extraJSON)
	typeInfo := unmarshalMap(typeJSON)

	uid := firstNonEmpty(mapFieldStr(userInfo, "uid"), ctx.UID)
	token := firstNonEmpty(mapFieldStr(userInfo, "token"), ctx.Token)
	roleID := firstNonEmpty(mapFieldStr(userInfo, "roleId", "roleid"), mapFieldStr(extraInfo, "roleID", "roleId"), uid)
	roleName := firstNonEmpty(mapFieldStr(userInfo, "roleName", "nickName"), mapFieldStr(extraInfo, "roleName"))
	serverID := firstNonEmpty(mapFieldStr(userInfo, "serverId", "zoneId", "serviceId", "serverid"), mapFieldStr(extraInfo, "serverID", "serverId"))
	ndid := firstNonEmpty(mapFieldStr(userInfo, "deviceId", "ndid"), ctx.DeviceID, "00000000000000000000000000000000_000000000000")
	lang := firstNonEmpty(mapFieldStr(setupInfo, "gameLanguage"), "zh")

	out := rawURL

	// 1. CustomerForSDK augmentation (QWebViewInGameMgr::openWebPageByLauncher 0x496282..0x497773).
	if strings.Contains(out, "CustomerForSDK") {
		if u, err := url.Parse(out); err == nil {
			q := u.Query()
			setIfMissing := func(key, val string) {
				if val != "" && q.Get(key) == "" {
					q.Set(key, val)
				}
			}
			setIfMissing("barStyle", "2")
			setIfMissing("uid", uid)
			setIfMissing("token", token)
			setIfMissing("roleid", roleID)
			setIfMissing("roleName", roleName)
			setIfMissing("serverid", serverID)
			setIfMissing("ndid", ndid)
			setIfMissing("ostype", "4")
			setIfMissing("lang", lang)
			setIfMissing("appid", cnproto.AppIDString)
			setIfMissing("currentCountry", "CN")
			u.RawQuery = q.Encode()
			out = u.String()
		}
		return out
	}

	// 2. Survey augmentation & roleSign (WebPageInGameController::setConfigInfo 0x6f69e8..0x6f7070).
	isSurvey := strings.EqualFold(strings.TrimSpace(mapFieldStr(typeInfo, "type")), "surveys") ||
		isTruthyExtra(typeInfo["isSurvey"]) ||
		isTruthyExtra(extraInfo["isSurvey"])
	if isSurvey && (uid != "" || roleID != "" || serverID != "") {
		if u, err := url.Parse(out); err == nil {
			q := u.Query()
			if q.Get("roleSign") == "" && (q.Get("uid") == "" || q.Get("roleid") == "" || q.Get("serverid") == "") {
				rawSuffix := fmt.Sprintf("uid=%s&roleid=%s&serverid=%s", uid, roleID, serverID)
				encodedSuffix := "uid=" + url.QueryEscape(uid) + "&roleid=" + url.QueryEscape(roleID) + "&serverid=" + url.QueryEscape(serverID)
				if sig := mapFieldStr(extraInfo, "signature"); sig != "" {
					sum := md5.Sum([]byte(rawSuffix + sig))
					encodedSuffix += "&roleSign=" + hex.EncodeToString(sum[:])
				}
				if u.RawQuery == "" {
					u.RawQuery = encodedSuffix
				} else {
					u.RawQuery = u.RawQuery + "&" + encodedSuffix
				}
				out = u.String()
			}
		}
	}

	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func sanitizeUAToken(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return fallback
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c >= 0x7F {
			return fallback
		}
	}
	return s
}

func cleanPhoneSystemVersion(osVer string) string {
	s := strings.TrimSpace(osVer)
	s = strings.TrimPrefix(s, "Microsoft Windows NT ")
	s = strings.TrimPrefix(s, "Windows ")
	s = strings.TrimSpace(s)
	if s == "" {
		return "10.0.22631"
	}
	return sanitizeUAToken(s, "10.0.22631")
}

// UserAgentSuffix constructs the official WPActivitySDK User-Agent suffix
// expected by game web events.
func UserAgentSuffix(ctx ContextData) string {
	sdkVer := "5.159.0"
	pkg := firstNonEmpty(ctx.PackageName, "com.pwrd.hte")
	if setup := unmarshalMap(ctx.SetupJSON); setup != nil {
		if v := mapFieldStr(setup, "sdkVersion"); v != "" {
			sdkVer = sanitizeUAToken(v, sdkVer)
		}
	}
	if user := unmarshalMap(ctx.UserInfoJSON); user != nil {
		if v := mapFieldStr(user, "channelPackageName", "packageName"); v != "" {
			pkg = sanitizeUAToken(v, pkg)
		}
	}
	appVer := sanitizeUAToken(ctx.AppVersion, "1.0.0")
	osVer := cleanPhoneSystemVersion(ctx.OSVersion)
	return "Adr HDGamePc/1.0 sdkname/pcactivtysdk sdkversion/" + sdkVer +
		" os/4 appversion/" + appVer +
		" packagename/" + sanitizeUAToken(pkg, "com.pwrd.hte") +
		" osversion/" + osVer
}

func parseExtendMap(userInfo map[string]any) map[string]any {
	out := make(map[string]any)
	if userInfo == nil {
		return out
	}
	for _, key := range []string{"extendMap", "extraInfo"} {
		raw, ok := userInfo[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case map[string]any:
			for k, val := range v {
				out[k] = val
			}
			return out
		case string:
			if parsed := unmarshalMap([]byte(v)); parsed != nil {
				for k, val := range parsed {
					out[k] = val
				}
				return out
			}
		}
	}
	return out
}

// BuildDeviceInfoJSON builds the exact official NTEGame.exe getDeviceInfo
// response (0x3896c0..0x38b4a9) combining op 0x73 role info, op 0xA5 setup,
// boot channel config, and current session identity. Every scalar in result is
// encoded as a JSON string and extendMap is a nested JSON object. Callers must
// only serve this to trusted origins.
func BuildDeviceInfoJSON(ctx ContextData) []byte {
	userInfo := unmarshalMap(ctx.UserInfoJSON)
	setupInfo := unmarshalMap(ctx.SetupJSON)

	uid := firstNonEmpty(mapFieldStr(userInfo, "uid"), ctx.UID)
	token := firstNonEmpty(mapFieldStr(userInfo, "token"), ctx.Token)
	laohuUID := firstNonEmpty(mapFieldStr(userInfo, "laohuuid", "channelUid"), ctx.ChannelUID, uid)
	laohuToken := firstNonEmpty(mapFieldStr(userInfo, "laohutoken", "userChannelToken"), ctx.ChannelToken, token)
	serverID := mapFieldStr(userInfo, "serverId", "zoneId", "serviceId")
	serverName := mapFieldStr(userInfo, "serverName", "zoneName", "serviceName")
	roleID := firstNonEmpty(mapFieldStr(userInfo, "roleId", "roleid"), uid)
	roleLevel := mapFieldStr(userInfo, "level", "roleLevel")
	roleName := mapFieldStr(userInfo, "roleName", "nickName")
	roleVip := firstNonEmpty(mapFieldStr(userInfo, "vip", "roleVip"), "0")
	avatar := mapFieldStr(userInfo, "avatar")
	roleIconURL := firstNonEmpty(mapFieldStr(userInfo, "roleIconUrl"), avatar)
	gameLang := firstNonEmpty(mapFieldStr(setupInfo, "gameLanguage"), "zh_CN")
	sdkVer := firstNonEmpty(mapFieldStr(setupInfo, "sdkVersion"), "5.159.0")
	pkg := firstNonEmpty(mapFieldStr(userInfo, "channelPackageName", "packageName"), ctx.PackageName, "com.pwrd.hte")
	channelID := firstNonEmpty(mapFieldStr(userInfo, "channelId"), ctx.ChannelID, "9")
	channelAppID := firstNonEmpty(mapFieldStr(userInfo, "channelAppId"), ctx.ChannelAppID)
	ndid := firstNonEmpty(mapFieldStr(userInfo, "deviceId", "ndid"), ctx.DeviceID, "00000000000000000000000000000000_000000000000")
	sessionID := firstNonEmpty(ctx.SessionID, "00000000000000000000000000000000")
	appVer := sanitizeUAToken(ctx.AppVersion, "1.0.0")
	osVer := cleanPhoneSystemVersion(ctx.OSVersion)

	extendMap := parseExtendMap(userInfo)
	extendMap["lang"] = gameLang
	extendMap["laohuuid"] = laohuUID
	extendMap["laohutoken"] = laohuToken
	if _, exists := extendMap["userStr"]; !exists {
		extendMap["userStr"] = mapFieldStr(userInfo, "userStr")
	}

	result := map[string]any{
		"deviceLanguage":     gameLang,
		"net":                "wLan",
		"deviceName":         "WindowsPc",
		"osType":             "4",
		"totalMemory":        "16384",
		"memory":             "8192",
		"simOperatorCode":    "NULL",
		"appVersion":         appVer,
		"deviceModel":        "WindowsPc",
		"deviceTimeZone":     "+08:00",
		"iosIdfa":            "NULL",
		"portrait":           "1",
		"channelId":          channelID,
		"channelAppId":       channelAppID,
		"packageName":        pkg,
		"phoneSystemVersion": osVer,
		"sdkVersion":         sdkVer,
		"ndid":               ndid,
		"mediaId":            "11",
		"appId":              cnproto.AppIDString,
		"session":            sessionID,
		"uid":                uid,
		"token":              token,
		"laohuuid":           laohuUID,
		"laohutoken":         laohuToken,
		"nickname":           firstNonEmpty(mapFieldStr(userInfo, "nickname"), roleName),
		"accountDisplayName": firstNonEmpty(mapFieldStr(userInfo, "accountDisplayName"), roleName),
		"serviceId":          serverID,
		"serviceName":        serverName,
		"serverId":           serverID,
		"serverName":         serverName,
		"roleId":             roleID,
		"level":              roleLevel,
		"roleLevel":          roleLevel,
		"roleName":           roleName,
		"vip":                roleVip,
		"roleVip":            roleVip,
		"roleIconUrl":        roleIconURL,
		"bluetoothName":      "pc",
		"occupation":         mapFieldStr(userInfo, "occupation"),
		"avatar":             avatar,
		"sect":               mapFieldStr(userInfo, "sect"),
		"lang":               gameLang,
		"gameLanguage":       gameLang,
		"boardMaterialHost":  mapFieldStr(setupInfo, "boardMaterialHost"),
		"extendMap":          extendMap,
	}

	out, err := json.Marshal(map[string]any{
		"code":    0,
		"message": "Success",
		"result":  result,
	})
	if err != nil {
		return []byte(`{"code":0,"message":"Success","result":{}}`)
	}
	return out
}

// BuildLoginDataJSON builds the exact official NTEGame.exe custom
// type=="getLoginData" response (0x38c7c0..0x38d499). Callers must only serve
// this to trusted origins.
func BuildLoginDataJSON(ctx ContextData) []byte {
	userInfo := unmarshalMap(ctx.UserInfoJSON)
	setupInfo := unmarshalMap(ctx.SetupJSON)

	uid := firstNonEmpty(mapFieldStr(userInfo, "uid"), ctx.UID)
	token := firstNonEmpty(mapFieldStr(userInfo, "token"), ctx.Token)
	serverID := mapFieldStr(userInfo, "serverId", "zoneId", "serviceId")
	serverName := mapFieldStr(userInfo, "serverName", "zoneName", "serviceName")
	roleID := firstNonEmpty(mapFieldStr(userInfo, "roleId", "roleid"), uid)
	gameLang := firstNonEmpty(mapFieldStr(setupInfo, "gameLanguage"), "zh_CN")
	sdkVer := firstNonEmpty(mapFieldStr(setupInfo, "sdkVersion"), "5.159.0")
	udid := firstNonEmpty(mapFieldStr(userInfo, "deviceId", "ndid"), ctx.DeviceID, "00000000000000000000000000000000_000000000000")

	result := map[string]any{
		"appId":      cnproto.AppIDString,
		"locale":     gameLang,
		"mediaid":    "11",
		"os":         "4",
		"osType":     "4",
		"platform":   "pc",
		"roleId":     roleID,
		"roleClass":  mapFieldStr(userInfo, "occupation", "roleClass"),
		"roleLevel":  mapFieldStr(userInfo, "level", "roleLevel"),
		"roleName":   mapFieldStr(userInfo, "roleName", "nickName"),
		"roleSex":    mapFieldStr(userInfo, "gender", "roleSex"),
		"roleVip":    firstNonEmpty(mapFieldStr(userInfo, "vip", "roleVip"), "0"),
		"sdkVersion": sdkVer,
		"serverId":   serverID,
		"serverName": serverName,
		"uid":        uid,
		"token":      token,
		"udid":       udid,
	}

	out, err := json.Marshal(map[string]any{
		"code":    0,
		"message": "Success",
		"result":  result,
	})
	if err != nil {
		return []byte(`{"code":0,"message":"Success","result":{}}`)
	}
	return out
}
