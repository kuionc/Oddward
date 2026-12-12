// SPDX-License-Identifier: GPL-3.0-or-later
//go:build windows

package native

import (
	"encoding/json"
	"strings"
)

type preloadConfig struct {
	AllowEsc bool `json:"allowEsc"`
}

// buildPreloadScript builds the WebView2 preload script that installs the
// exact official NTEBrowser.exe WebViewJavascriptBridge contract (with JSON
// string callbacks for callWmNative and 3-argument invokeWmNative), global
// CloseWindow/Refresh/CopyToClipboard helpers, and optional Escape close
// handling. All visual chrome (backdrop, 35 px titlebar, loading and error
// states) is rendered natively by MyGo outside the webpage DOM.
func buildPreloadScript(cfg preloadConfig) string {
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		rawCfg = []byte(`{"allowEsc":true}`)
	}
	safeCfg := strings.ReplaceAll(string(rawCfg), "</", `<\/`)

	return `(function(){
  if (window.__oddwardBridgeInstalled) return;
  window.__oddwardBridgeInstalled = true;

  var cfg = ` + safeCfg + `;
  var handlers = Object.create(null);
  var pending = Object.create(null);

  function safeStringify(v) {
    if (typeof v === "string") return v;
    if (v === undefined || v === null) return "{}";
    try { return JSON.stringify(v); } catch (_) { return "{}"; }
  }

  function invokeGo(handlerName, payload) {
    if (!window.mygo || typeof window.mygo.call !== "function") {
      return Promise.resolve(JSON.stringify({mode: "sync", data: JSON.stringify({code: -1, message: "bridge unavailable"})}));
    }
    return window.mygo.call("WmBridge.Call", String(handlerName || ""), safeStringify(payload));
  }

  var bridge = {
    init: function(defaultHandler) {
      if (typeof defaultHandler === "function") {
        handlers.__default = defaultHandler;
      }
    },
    registerHandler: function(name, cb) {
      if (typeof name === "string" && typeof cb === "function") {
        handlers[name] = cb;
      }
    },
    callHandler: function(name, data, cb) {
      // Official NTEBrowser.exe invokeWmNative signature:
      // callHandler("invokeWmNative", methodName, paramsObj)
      if (name === "invokeWmNative") {
        var paramsObj = (cb !== undefined && typeof cb !== "function") ? cb : {};
        var callback = (typeof cb === "function") ? cb : null;
        invokeGo("invokeWmNative", {
          method: String(data || ""),
          params: safeStringify(paramsObj)
        }).then(function(raw) {
          if (!callback) return;
          var parsed = null;
          try { parsed = JSON.parse(raw); } catch (_) {}
          var out = parsed && typeof parsed.data === "string" ? parsed.data : String(raw || "");
          try { callback(out); } catch (_) {}
        }).catch(function() {});
        return;
      }

      if (typeof data === "function" && cb === undefined) {
        cb = data;
        data = {};
      }
      invokeGo(name, data).then(function(raw) {
        var parsed = null;
        try { parsed = JSON.parse(raw); } catch (_) {}
        if (parsed && parsed.mode === "async" && parsed.callbackId) {
          if (typeof cb === "function") {
            pending[String(parsed.callbackId)] = cb;
          }
          return;
        }
        if (typeof cb === "function") {
          var out = parsed && typeof parsed.data === "string" ? parsed.data : String(raw || "");
          try { cb(out); } catch (_) {}
        }
      }).catch(function() {
        if (typeof cb === "function") {
          try { cb(JSON.stringify({code: -1, message: "bridge error"})); } catch (_) {}
        }
      });
    },
    send: function(data, cb) {
      this.callHandler("callWmNative", data, cb);
    }
  };

  window.WebViewJavascriptBridge = bridge;
  window.CloseWindow = function() {
    invokeGo("__oddward", {op: "close"});
  };
  window.Refresh = function() {
    invokeGo("__oddward", {op: "reload"});
  };
  window.CopyToClipboard = function(text) {
    invokeGo("__oddward", {op: "copy", text: String(text == null ? "" : text)});
  };

  if (window.mygo && typeof window.mygo.on === "function") {
    window.mygo.on("wm:jsResp", function(payload) {
      if (!payload || !payload.callbackId) return;
      var key = String(payload.callbackId);
      var cb = pending[key];
      if (!cb) return;
      delete pending[key];
      try { cb(typeof payload.data === "string" ? payload.data : safeStringify(payload.data)); } catch (_) {}
    });

    window.mygo.on("wm:nativeToJs", function(payload) {
      if (!payload) return;
      var fn = handlers["nativeToJs"] || (payload.method && handlers[payload.method]) || handlers.__default;
      var parsedParams = payload.params;
      if (typeof parsedParams === "string" && parsedParams.length > 0) {
        try { parsedParams = JSON.parse(parsedParams); } catch (_) {}
      }
      var msg = JSON.stringify({type: payload.method || "", data: parsedParams === undefined ? "" : parsedParams});
      var replied = false;
      var replyFn = function(resp) {
        if (replied) return;
        replied = true;
        invokeGo("nativeToJsResp", {
          seqId: payload.seqId || 0,
          handlerName: payload.method || "nativeToJs",
          data: safeStringify(resp)
        });
      };
      if (typeof fn === "function") {
        try { fn(msg, replyFn); } catch (_) {}
      }
    });
  }

  function fireBridgeReady() {
    try {
      var ev = new CustomEvent("WebViewJavascriptBridgeReady", {detail: bridge});
      ev.bridge = bridge;
      document.dispatchEvent(ev);
    } catch (_) {}
    if (Array.isArray(window.WVJBCallbacks)) {
      var list = window.WVJBCallbacks.slice();
      window.WVJBCallbacks.length = 0;
      for (var i = 0; i < list.length; i++) {
        try { if (typeof list[i] === "function") list[i](bridge); } catch (_) {}
      }
    }
  }

  if (cfg.allowEsc) {
    window.addEventListener("keydown", function(e) {
      if (!e.defaultPrevented && e.key === "Escape") {
        e.preventDefault();
        invokeGo("__oddward", {op: "close"});
      }
    }, true);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", fireBridgeReady, {once: true});
  } else {
    Promise.resolve().then(fireBridgeReady);
  }
})();`
}
