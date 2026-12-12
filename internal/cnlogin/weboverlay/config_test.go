// SPDX-License-Identifier: GPL-3.0-or-later

package weboverlay

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
)

func TestParseLayoutAndComputeRect(t *testing.T) {
	t.Run("default frameless transparent full client", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:     []byte("https://act.laohu.com/event/1"),
			WebView: true,
		})
		if !l.Frameless || !l.Transparent || l.ShowTopBar || !l.AllowEsc || l.NeedsChromeContainer() {
			t.Fatalf("unexpected default layout: %+v", l)
		}
		x, y, w, h := ComputeRect(l, 1920, 1080)
		if x != 0 || y != 0 || w != 1920 || h != 1080 {
			t.Fatalf("full rect = (%d,%d,%d,%d)", x, y, w, h)
		}
	})

	t.Run("framed barStyle=1 uses gameW-400 x gameH-100 centered", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:     []byte("https://act.laohu.com/notice?barStyle=1&esc=0&webBgColor=181A20"),
			WebView: true,
		})
		if l.Frameless || l.Transparent || !l.ShowTopBar || !l.BackBtn || !l.ForwardBtn || l.AllowEsc || l.WebBgColor != "#181A20" || !l.NeedsChromeContainer() {
			t.Fatalf("unexpected barStyle=1 layout: %+v", l)
		}
		x, y, w, h := ComputeRect(l, 1600, 900)
		if w != 1200 || h != 800 || x != 200 || y != 50 {
			t.Fatalf("framed rect = (%d,%d,%d,%d)", x, y, w, h)
		}
	})

	t.Run("base64 barStyle JSON decodes title, useheader and buttons", func(t *testing.T) {
		raw := `{"barState":"1","backState":"1","forwardState":"0","refreshState":"1","browserState":"1","useheader":true,"bgColor":"#101218","title":{"title":"活动公告"}}`
		enc := base64.StdEncoding.EncodeToString([]byte(raw))
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:     []byte("https://act.laohu.com/a?barStyle=" + enc),
			WebView: true,
		})
		if !l.ShowTopBar || !l.BackBtn || l.ForwardBtn || !l.RefreshBtn || !l.BrowserBtn || !l.UseHeader || l.BarBgColor != "#101218" || l.Title != "活动公告" {
			t.Fatalf("unexpected base64 barStyle layout: %+v", l)
		}
	})

	t.Run("survey defaults to framed 80% with refresh button", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:      []byte("https://act.laohu.com/survey"),
			TypeJSON: []byte(`{"type":"surveys"}`),
			WebView:  true,
		})
		if !l.IsSurvey || !l.ShowTopBar || !l.RefreshBtn || l.Percent < 0.79 || l.Percent > 0.81 {
			t.Fatalf("unexpected survey layout: %+v", l)
		}
		x, y, w, h := ComputeRect(l, 1600, 900)
		if w != 1280 || h != 720 || x != 160 || y != 90 {
			t.Fatalf("survey rect = (%d,%d,%d,%d)", x, y, w, h)
		}
	})

	t.Run("percent and ratio and liveshow max clamp", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:       []byte("https://act.laohu.com/live"),
			ExtraJSON: []byte(`{"percent":80,"ratio":1.778,"canTouchOutside":true}`),
			TypeJSON:  []byte(`{"type":"liveshow"}`),
			WebView:   true,
		})
		if !l.IsLiveShow || !l.CanTouchOutside || l.Percent < 0.79 || l.Percent > 0.81 {
			t.Fatalf("unexpected liveshow layout: %+v", l)
		}
		x, y, w, h := ComputeRect(l, 1920, 1080)
		if w != 864 || h != 486 || x != (1920-864)/2 || y != (1080-486)/2 {
			t.Fatalf("liveshow rect = (%d,%d,%d,%d)", x, y, w, h)
		}
	})

	t.Run("custom rect from extraJson is clamped to client", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:       []byte("https://act.laohu.com/box"),
			ExtraJSON: []byte(`{"x":100,"y":80,"width":640,"height":480}`),
			WebView:   true,
		})
		x, y, w, h := ComputeRect(l, 1280, 720)
		if x != 100 || y != 80 || w != 640 || h != 480 {
			t.Fatalf("custom rect = (%d,%d,%d,%d)", x, y, w, h)
		}
	})

	t.Run("deeplink forces external browser only when truthy", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:       []byte("https://act.laohu.com/ext"),
			ExtraJSON: []byte(`{"deeplink":"1"}`),
			WebView:   true,
		})
		if !l.OpenExternal {
			t.Fatalf("expected OpenExternal=true for deeplink")
		}
		for _, falsy := range []string{`{"deeplink":""}`, `{"deeplink":false}`, `{"deeplink":0}`, `{"deeplink":null}`} {
			lf := ParseLayout(cnproto.OpenURLRequest{
				URL:       []byte("https://act.laohu.com/in"),
				ExtraJSON: []byte(falsy),
				WebView:   true,
			})
			if lf.OpenExternal {
				t.Fatalf("falsy deeplink %s unexpectedly set OpenExternal=true", falsy)
			}
		}
	})

	t.Run("compliance dialog ShowTopBar defaults all toolbar buttons", func(t *testing.T) {
		l := ParseLayout(cnproto.OpenURLRequest{
			URL:        []byte(cnproto.ComplianceProtocolURL),
			ShowTopBar: true,
		})
		if !l.ShowTopBar || !l.BackBtn || !l.ForwardBtn || !l.RefreshBtn || !l.BrowserBtn {
			t.Fatalf("unexpected compliance layout: %+v", l)
		}
	})
}

func TestIsOriginTrusted(t *testing.T) {
	initURL := "https://survey.custom-event.example/form?id=1"
	cases := []struct {
		page string
		want bool
	}{
		{"https://act.laohu.com/event", true},
		{"https://laohu.com/x", true},
		{"https://static.wanmei.com/page", true},
		{"https://event.pwrd.com/a", true},
		{"https://hd.perfectworld.com/a", true},
		{"https://cdn.wmupd.com/a", true},
		{"https://survey.custom-event.example/step2", true},
		{"http://survey.custom-event.example/step2", false},
		{"http://act.laohu.com/downgraded", false},
		{"https://evil-laohu.com/phish", false},
		{"https://laohu.com.attacker.test/phish", false},
		{"https://other.example/page", false},
		{"javascript:alert(1)", false},
		{"file:///C:/Windows/win.ini", false},
	}
	for _, tc := range cases {
		if got := IsOriginTrusted(tc.page, initURL); got != tc.want {
			t.Errorf("IsOriginTrusted(%q) = %v, want %v", tc.page, got, tc.want)
		}
	}
}

func TestIsCloseURL(t *testing.T) {
	for _, u := range []string{
		"https://act.laohu.com/close.click",
		"https://pay.laohu.com/goods.close?ok=1",
		"https://localhost.com//qqpayclose",
		"https://act.laohu.com/sdk/onClose",
	} {
		if !IsCloseURL(u) {
			t.Errorf("IsCloseURL(%q) = false, want true", u)
		}
	}
	for _, u := range []string{
		"https://act.laohu.com/event/overview",
		"https://act.laohu.com/closeable",
	} {
		if IsCloseURL(u) {
			t.Errorf("IsCloseURL(%q) = true, want false", u)
		}
	}
}

func TestAugmentActivityURLAndDeviceInfoAndLoginData(t *testing.T) {
	ctx := ContextData{
		UID:          "u100",
		Token:        "tok-abc",
		ChannelUID:   "ch-1",
		ChannelToken: "chtok",
		DeviceID:     "dev-9",
		SessionID:    "0123456789abcdef0123456789abcdef",
		ChannelID:    "9",
		ChannelAppID: "10086",
		PackageName:  "com.pwrd.hte",
		AppVersion:   "2.1.0",
		OSVersion:    "Microsoft Windows NT 10.0.22631",
		UserInfoJSON: []byte(`{"roleId":7701,"roleName":"Tester","serverId":3001,"serverName":"Hethereau","level":45,"vip":2,"extendMap":{"extra":"yes"}}`),
		SetupJSON:    []byte(`{"sdkVersion":"5.159.0","gameLanguage":"zh_CN","boardMaterialHost":"https://cdn.laohu.com"}`),
	}

	// Normal URL untouched.
	untouched := "https://act.laohu.com/event?x=1"
	if got := AugmentActivityURL(untouched, nil, nil, ctx); got != untouched {
		t.Fatalf("non-survey/non-customer URL modified: %q", got)
	}

	// Survey URL appends uid, roleid, serverid and MD5 roleSign.
	surveyURL := AugmentActivityURL("https://survey.laohu.com/q?id=5", []byte(`{"signature":"salt123"}`), []byte(`{"type":"surveys"}`), ctx)
	wantRaw := "uid=u100&roleid=7701&serverid=3001salt123"
	sum := md5.Sum([]byte(wantRaw))
	wantSign := hex.EncodeToString(sum[:])
	for _, needle := range []string{"id=5", "uid=u100", "roleid=7701", "serverid=3001", "roleSign=" + wantSign} {
		if !strings.Contains(surveyURL, needle) {
			t.Errorf("survey URL missing %q: %s", needle, surveyURL)
		}
	}

	// CustomerForSDK appends barStyle=2 + CN auth params.
	csURL := AugmentActivityURL("https://cs.laohu.com/CustomerForSDK?foo=bar", nil, nil, ctx)
	for _, needle := range []string{"barStyle=2", "uid=u100", "roleid=7701", "serverid=3001", "ndid=dev-9", "appid=1289", "currentCountry=CN"} {
		if !strings.Contains(csURL, needle) {
			t.Errorf("customer URL missing %q: %s", needle, csURL)
		}
	}

	// User-Agent suffix.
	ua := UserAgentSuffix(ctx)
	if ua != "Adr HDGamePc/1.0 sdkname/pcactivtysdk sdkversion/5.159.0 os/4 appversion/2.1.0 packagename/com.pwrd.hte osversion/10.0.22631" {
		t.Fatalf("UA = %q", ua)
	}

	// Official getDeviceInfo exact schema: serviceId, serviceName, osType="4", nested extendMap with laohuuid/laohutoken/lang/userStr, string scalars.
	raw := BuildDeviceInfoJSON(ctx)
	var resp struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Result  map[string]any `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("BuildDeviceInfoJSON invalid JSON: %v", err)
	}
	if resp.Code != 0 || resp.Message != "Success" {
		t.Fatalf("unexpected envelope: %+v", resp)
	}
	for k, want := range map[string]string{
		"osType":             "4",
		"deviceName":         "WindowsPc",
		"uid":                "u100",
		"token":              "tok-abc",
		"serviceId":          "3001",
		"serviceName":        "Hethereau",
		"roleId":             "7701",
		"roleLevel":          "45",
		"roleVip":            "2",
		"channelId":          "9",
		"channelAppId":       "10086",
		"sdkVersion":         "5.159.0",
		"phoneSystemVersion": "10.0.22631",
		"session":            "0123456789abcdef0123456789abcdef",
	} {
		got, ok := resp.Result[k].(string)
		if !ok || got != want {
			t.Errorf("result[%q] = %#v, want string %q", k, resp.Result[k], want)
		}
	}
	extMap, ok := resp.Result["extendMap"].(map[string]any)
	if !ok {
		t.Fatalf("extendMap not a nested JSON object: %#v", resp.Result["extendMap"])
	}
	if extMap["laohuuid"] != "ch-1" || extMap["laohutoken"] != "chtok" || extMap["lang"] != "zh_CN" || extMap["extra"] != "yes" {
		t.Fatalf("unexpected extendMap: %+v", extMap)
	}

	// Official getLoginData exact schema.
	rawLogin := BuildLoginDataJSON(ctx)
	var loginResp struct {
		Code   int               `json:"code"`
		Result map[string]string `json:"result"`
	}
	if err := json.Unmarshal(rawLogin, &loginResp); err != nil {
		t.Fatalf("BuildLoginDataJSON invalid JSON: %v", err)
	}
	if loginResp.Code != 0 || loginResp.Result["appId"] != "1289" || loginResp.Result["os"] != "4" || loginResp.Result["osType"] != "4" || loginResp.Result["serverId"] != "3001" || loginResp.Result["roleId"] != "7701" || loginResp.Result["uid"] != "u100" {
		t.Fatalf("unexpected loginData: %+v", loginResp)
	}
}
