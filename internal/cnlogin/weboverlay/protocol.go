// SPDX-License-Identifier: GPL-3.0-or-later

// Package weboverlay is the isolated stdio bridge to Oddward's in-game
// WebView2 activity overlay helper process (--cnweb-ui). Sensitive URLs,
// tokens and role JSON are never formatted or logged.
package weboverlay

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nerv-base/Oddward/internal/cnlogin/cnproto"
)

const MaxFrame = 96 << 10

var ErrProtocol = errors.New("web overlay protocol rejected")

// ContextData delivers non-persisted in-memory game & session context to the
// isolated overlay helper so trusted activity pages can query getDeviceInfo /
// getUserMes without granting the helper any database or credential-store I/O.
type ContextData struct {
	GameProcessID    uint32 `json:"gameProcessId,omitempty"`
	GameCreationTime string `json:"gameCreationTime,omitempty"`
	UID              string `json:"uid,omitempty"`
	Token            string `json:"token,omitempty"`
	ChannelUID       string `json:"channelUid,omitempty"`
	ChannelToken     string `json:"channelToken,omitempty"`
	DeviceID         string `json:"deviceId,omitempty"`
	SessionID        string `json:"sessionId,omitempty"`
	ChannelID        string `json:"channelId,omitempty"`
	ChannelAppID     string `json:"channelAppId,omitempty"`
	PackageName      string `json:"packageName,omitempty"`
	AppVersion       string `json:"appVersion,omitempty"`
	OSVersion        string `json:"osVersion,omitempty"`
	UserInfoJSON     []byte `json:"userInfoJson,omitempty"`
	SetupJSON        []byte `json:"setupJson,omitempty"`
}

// Zero wipes sensitive byte buffers and clears strings.
func (c *ContextData) Zero() {
	clear(c.UserInfoJSON)
	clear(c.SetupJSON)
	c.UserInfoJSON = nil
	c.SetupJSON = nil
	c.UID = ""
	c.Token = ""
	c.ChannelUID = ""
	c.ChannelToken = ""
	c.DeviceID = ""
	c.SessionID = ""
}

func (c ContextData) safeString() string { return "weboverlay.ContextData{redacted}" }
func (c ContextData) String() string     { return c.safeString() }
func (c ContextData) GoString() string   { return c.safeString() }
func (c ContextData) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", c.safeString())
		return
	}
	_, _ = io.WriteString(f, c.safeString())
}

// OpenCommand opens or replaces the active in-game activity webview URL.
type OpenCommand struct {
	URL        []byte `json:"url"`
	ExtraJSON  []byte `json:"extraJson,omitempty"`
	TypeJSON   []byte `json:"typeJson,omitempty"`
	Identifier string `json:"identifier,omitempty"`
	WebView    bool   `json:"webview,omitempty"`
	ShowTopBar bool   `json:"showTopBar,omitempty"`
}

func (c *OpenCommand) Zero() {
	clear(c.URL)
	clear(c.ExtraJSON)
	clear(c.TypeJSON)
	c.URL = nil
	c.ExtraJSON = nil
	c.TypeJSON = nil
	c.Identifier = ""
}

func (c OpenCommand) safeString() string { return "weboverlay.OpenCommand{redacted}" }
func (c OpenCommand) String() string     { return c.safeString() }
func (c OpenCommand) GoString() string   { return c.safeString() }
func (c OpenCommand) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", c.safeString())
		return
	}
	_, _ = io.WriteString(f, c.safeString())
}

// ControlCommand relays an op 0x78 game -> webview control or nativeToJs frame.
type ControlCommand struct {
	Identifier string `json:"identifier,omitempty"`
	Action     int32  `json:"action"`
	Method     string `json:"method,omitempty"`
	Params     []byte `json:"params,omitempty"`
	SeqID      uint32 `json:"seqId,omitempty"`
}

func (c *ControlCommand) Zero() {
	clear(c.Params)
	c.Params = nil
	c.Identifier = ""
	c.Method = ""
	c.Action = 0
	c.SeqID = 0
}

func (c ControlCommand) safeString() string {
	return fmt.Sprintf("weboverlay.ControlCommand{action:%d}", c.Action)
}
func (c ControlCommand) String() string   { return c.safeString() }
func (c ControlCommand) GoString() string { return c.safeString() }
func (c ControlCommand) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", c.safeString())
		return
	}
	_, _ = io.WriteString(f, c.safeString())
}

// JSResponseCommand relays an op 0x8E sendResponseToJs reply from the game.
type JSResponseCommand struct {
	CallbackID  uint32 `json:"callbackId"`
	Identifier  string `json:"identifier,omitempty"`
	HandlerName string `json:"handlerName,omitempty"`
	Data        []byte `json:"data,omitempty"`
}

func (c *JSResponseCommand) Zero() {
	clear(c.Data)
	c.Data = nil
	c.Identifier = ""
	c.HandlerName = ""
	c.CallbackID = 0
}

func (c JSResponseCommand) safeString() string {
	return fmt.Sprintf("weboverlay.JSResponseCommand{callback:%d}", c.CallbackID)
}
func (c JSResponseCommand) String() string   { return c.safeString() }
func (c JSResponseCommand) GoString() string { return c.safeString() }
func (c JSResponseCommand) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", c.safeString())
		return
	}
	_, _ = io.WriteString(f, c.safeString())
}

// Event carries one helper -> launcher message (or window_bound ack).
type Event struct {
	Kind        string `json:"kind"`
	Identifier  string `json:"identifier,omitempty"`
	ID          uint32 `json:"id,omitempty"`
	HandlerName string `json:"handlerName,omitempty"`
	Data        []byte `json:"data,omitempty"`
	URL         []byte `json:"url,omitempty"`
	Window      string `json:"window,omitempty"`
	GameWindow  string `json:"gameWindow,omitempty"`
	RequestID   string `json:"requestId,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func (e *Event) Zero() {
	clear(e.Data)
	clear(e.URL)
	e.Data = nil
	e.URL = nil
	e.Identifier = ""
	e.HandlerName = ""
	e.Reason = ""
}

func (e Event) safeString() string { return "weboverlay.Event{kind:" + e.Kind + "}" }
func (e Event) String() string     { return e.safeString() }
func (e Event) GoString() string   { return e.safeString() }
func (e Event) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", e.safeString())
		return
	}
	_, _ = io.WriteString(f, e.safeString())
}

// Envelope is one length-prefixed JSON wire frame between the launcher session
// and the isolated web overlay helper process.
type Envelope struct {
	Version    int                `json:"version"`
	Type       string             `json:"type"`
	Context    *ContextData       `json:"context,omitempty"`
	Open       *OpenCommand       `json:"open,omitempty"`
	Control    *ControlCommand    `json:"control,omitempty"`
	JSResponse *JSResponseCommand `json:"jsResponse,omitempty"`
	Event      *Event             `json:"event,omitempty"`
}

func (e *Envelope) Zero() {
	if e.Context != nil {
		e.Context.Zero()
	}
	if e.Open != nil {
		e.Open.Zero()
	}
	if e.Control != nil {
		e.Control.Zero()
	}
	if e.JSResponse != nil {
		e.JSResponse.Zero()
	}
	if e.Event != nil {
		e.Event.Zero()
	}
}

// ReadFrame reads, bounds-checks and validates one wire frame from r.
func ReadFrame(r io.Reader) (Envelope, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		if err == io.EOF {
			return Envelope{}, io.EOF
		}
		return Envelope{}, ErrProtocol
	}
	n := binary.LittleEndian.Uint32(h[:])
	if n == 0 || n > MaxFrame {
		return Envelope{}, ErrProtocol
	}
	data := make([]byte, n)
	defer clear(data)
	if _, err := io.ReadFull(r, data); err != nil {
		return Envelope{}, ErrProtocol
	}
	var m Envelope
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if !utf8.Valid(data) || d.Decode(&m) != nil || d.Decode(new(any)) != io.EOF || validateEnvelope(m) != nil {
		m.Zero()
		return Envelope{}, ErrProtocol
	}
	return m, nil
}

// WriteFrame validates and writes one bounded wire frame to w.
func WriteFrame(w io.Writer, m Envelope) error {
	if err := validateEnvelope(m); err != nil {
		return err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return ErrProtocol
	}
	defer clear(data)
	if len(data) == 0 || len(data) > MaxFrame {
		return ErrProtocol
	}
	var h [4]byte
	binary.LittleEndian.PutUint32(h[:], uint32(len(data)))
	if err := writeAll(w, h[:]); err != nil {
		return err
	}
	return writeAll(w, data)
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return errors.New("web overlay write failed")
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

func bounded(s string, max int) bool {
	return len(s) <= max && utf8.ValidString(s) && strings.IndexByte(s, 0) < 0
}

func boundedBytes(b []byte, max int) bool {
	return len(b) <= max && utf8.Valid(b) && bytes.IndexByte(b, 0) < 0
}

func nativeWindow(s string) (uintptr, bool) {
	n, err := strconv.ParseUint(s, 10, strconv.IntSize)
	return uintptr(n), err == nil && n != 0 && strconv.FormatUint(n, 10) == s
}

func windowRequestID(s string) (uint64, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil && n != 0 && strconv.FormatUint(n, 10) == s
}

func validateEnvelope(m Envelope) error {
	if m.Version != 1 {
		return ErrProtocol
	}
	present := 0
	if m.Context != nil {
		present++
	}
	if m.Open != nil {
		present++
	}
	if m.Control != nil {
		present++
	}
	if m.JSResponse != nil {
		present++
	}
	if m.Event != nil {
		present++
	}
	switch m.Type {
	case "context":
		if present == 1 && m.Context != nil {
			return validateContext(*m.Context)
		}
	case "open":
		if present == 1 && m.Open != nil {
			return validateOpen(*m.Open)
		}
	case "control":
		if present == 1 && m.Control != nil {
			return validateControl(*m.Control)
		}
	case "js_response":
		if present == 1 && m.JSResponse != nil {
			return validateJSResponse(*m.JSResponse)
		}
	case "event":
		if present == 1 && m.Event != nil {
			return validateEvent(*m.Event)
		}
	case "window_bound":
		if present == 1 && m.Event != nil && (m.Event.Kind == "bind_overlay" || m.Event.Kind == "embed_overlay") {
			return validateEvent(*m.Event)
		}
	case "close":
		if present == 0 {
			return nil
		}
	}
	return ErrProtocol
}

func validateContext(c ContextData) error {
	if c.GameProcessID != 0 || c.GameCreationTime != "" {
		created, err := strconv.ParseUint(c.GameCreationTime, 10, 64)
		if c.GameProcessID == 0 || err != nil || created == 0 || strconv.FormatUint(created, 10) != c.GameCreationTime {
			return ErrProtocol
		}
	}
	if !bounded(c.UID, 128) || !bounded(c.Token, 256) || !bounded(c.ChannelUID, 128) || !bounded(c.ChannelToken, 256) || !bounded(c.DeviceID, 128) || !bounded(c.SessionID, 128) || !bounded(c.ChannelID, 32) || !bounded(c.ChannelAppID, 64) || !bounded(c.PackageName, 128) || !bounded(c.AppVersion, 64) || !bounded(c.OSVersion, 64) {
		return ErrProtocol
	}
	if !boundedBytes(c.UserInfoJSON, 4096) || !boundedBytes(c.SetupJSON, cnproto.MaxWebJSONPayloadBytes) {
		return ErrProtocol
	}
	return nil
}

func validateOpen(o OpenCommand) error {
	if len(o.URL) == 0 || bytes.IndexByte(o.URL, 0) >= 0 {
		return ErrProtocol
	}
	if _, err := cnproto.ValidateWebURL(string(o.URL)); err != nil {
		return ErrProtocol
	}
	if !boundedBytes(o.ExtraJSON, 0x800) || !boundedBytes(o.TypeJSON, 0x800) || !bounded(o.Identifier, cnproto.MaxWebViewIDBytes) {
		return ErrProtocol
	}
	return nil
}

func validateControl(c ControlCommand) error {
	if !bounded(c.Identifier, cnproto.MaxWebViewIDBytes) || !bounded(c.Method, cnproto.MaxWebMethodBytes) || !boundedBytes(c.Params, 0x800) {
		return ErrProtocol
	}
	return nil
}

func validateJSResponse(r JSResponseCommand) error {
	if !bounded(r.Identifier, cnproto.MaxWebViewIDBytes) || !bounded(r.HandlerName, cnproto.MaxWebHandlerNameBytes) || !boundedBytes(r.Data, cnproto.MaxWebJSONPayloadBytes) {
		return ErrProtocol
	}
	return nil
}

func validateEvent(e Event) error {
	if !bounded(e.Identifier, cnproto.MaxWebViewIDBytes) || !bounded(e.HandlerName, cnproto.MaxWebHandlerNameBytes) || !boundedBytes(e.Data, cnproto.MaxWebJSONPayloadBytes) || !bounded(e.Reason, 256) {
		return ErrProtocol
	}
	if e.Kind == "bind_overlay" || e.Kind == "embed_overlay" {
		_, own := nativeWindow(e.Window)
		_, game := nativeWindow(e.GameWindow)
		_, req := windowRequestID(e.RequestID)
		if own && game && req && len(e.Data) == 0 && len(e.URL) == 0 && e.Identifier == "" && e.HandlerName == "" && e.ID == 0 && e.Reason == "" {
			return nil
		}
		return ErrProtocol
	}
	if e.Window != "" || e.GameWindow != "" || e.RequestID != "" {
		return ErrProtocol
	}
	switch e.Kind {
	case "ready", "unavailable":
		if len(e.Data) == 0 && len(e.URL) == 0 && e.Identifier == "" && e.HandlerName == "" && e.ID == 0 {
			return nil
		}
	case "opened", "closed":
		if len(e.Data) == 0 && len(e.URL) == 0 && e.HandlerName == "" && e.ID == 0 && e.Reason == "" {
			return nil
		}
	case "js_call_game", "native_to_js_resp":
		if len(e.URL) == 0 && e.Reason == "" {
			return nil
		}
	case "open_external", "open_webview":
		if len(e.Data) == 0 && e.HandlerName == "" && e.ID == 0 && e.Reason == "" {
			if len(e.URL) == 0 || bytes.IndexByte(e.URL, 0) >= 0 {
				return ErrProtocol
			}
			if _, err := cnproto.ValidateWebURL(string(e.URL)); err != nil {
				return ErrProtocol
			}
			return nil
		}
	}
	return ErrProtocol
}
