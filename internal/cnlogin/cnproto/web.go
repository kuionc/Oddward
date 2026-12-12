// SPDX-License-Identifier: GPL-3.0-or-later

package cnproto

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode/utf8"
)

// OpenURLRequest carries a validated in-game web event URL requested by the
// game SDK. URLs and JSON configs may contain session query tokens, so every
// formatting verb prints a redacted placeholder and callers must call Zero
// after use.
type OpenURLRequest struct {
	URL                 []byte
	ExtraJSON           []byte
	TypeJSON            []byte
	Identifier          string
	WebView             bool
	ShowTopBar          bool
	OpenInSystemBrowser bool
}

// Zero wipes sensitive byte buffers in place.
func (r *OpenURLRequest) Zero() {
	zero(r.URL)
	zero(r.ExtraJSON)
	zero(r.TypeJSON)
	r.URL = nil
	r.ExtraJSON = nil
	r.TypeJSON = nil
	r.Identifier = ""
	r.WebView = false
	r.ShowTopBar = false
	r.OpenInSystemBrowser = false
}

func (r OpenURLRequest) safeString() string {
	return fmt.Sprintf("OpenURLRequest{redacted webview:%v}", r.WebView)
}

func (r OpenURLRequest) String() string   { return r.safeString() }
func (r OpenURLRequest) GoString() string { return r.safeString() }

func (r OpenURLRequest) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", r.safeString())
		return
	}
	_, _ = io.WriteString(f, r.safeString())
}

// WebViewControl carries a decoded op 0x78 webview control or nativeToJs frame.
type WebViewControl struct {
	Identifier string
	Action     int32
	Method     string
	Params     []byte
	SeqID      uint32
}

// Zero wipes the params buffer in place.
func (c *WebViewControl) Zero() {
	zero(c.Params)
	c.Params = nil
	c.Identifier = ""
	c.Method = ""
	c.Action = 0
	c.SeqID = 0
}

func (c WebViewControl) safeString() string {
	return fmt.Sprintf("WebViewControl{redacted action:%d}", c.Action)
}

func (c WebViewControl) String() string   { return c.safeString() }
func (c WebViewControl) GoString() string { return c.safeString() }

func (c WebViewControl) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", c.safeString())
		return
	}
	_, _ = io.WriteString(f, c.safeString())
}

// JSResponse carries a decoded op 0x8E sendResponseToJs reply from the game.
type JSResponse struct {
	CallbackID  uint32
	Identifier  string
	HandlerName string
	Data        []byte
}

// Zero wipes the response data buffer in place.
func (r *JSResponse) Zero() {
	zero(r.Data)
	r.Data = nil
	r.Identifier = ""
	r.HandlerName = ""
	r.CallbackID = 0
}

func (r JSResponse) safeString() string {
	return fmt.Sprintf("JSResponse{redacted callback:%d}", r.CallbackID)
}

func (r JSResponse) String() string   { return r.safeString() }
func (r JSResponse) GoString() string { return r.safeString() }

func (r JSResponse) Format(f fmt.State, verb rune) {
	if verb == 'q' {
		fmt.Fprintf(f, "%q", r.safeString())
		return
	}
	_, _ = io.WriteString(f, r.safeString())
}

// ValidateWebURL checks that raw is a valid http or https URL within bounds.
// Returned errors never echo the input URL.
func ValidateWebURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 0 || len(s) > MaxWebURLBytes || !utf8.ValidString(s) {
		return "", fmt.Errorf("%w: web URL", ErrValue)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7F {
			return "", fmt.Errorf("%w: web URL control byte", ErrValue)
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" || u.User != nil {
		return "", fmt.Errorf("%w: web URL", ErrValue)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return "", fmt.Errorf("%w: unsupported web URL scheme", ErrValue)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("%w: web URL host", ErrValue)
	}
	return s, nil
}

// cString returns the slice before the first NUL byte in field. Unlike
// terminated, it tolerates post-NUL reuse residue in fixed C string buffers
// written by strncpy_s.
func cString(field []byte) ([]byte, bool) {
	n := bytes.IndexByte(field, 0)
	if n < 0 {
		return nil, false
	}
	return field[:n], true
}

// op 0x77, 0x10, 0x27, 0x73, 0x78, 0x8D/0x8E/0x8F body offsets (relative to body start, frame offset +12).
const (
	openWebViewURLOffset   = 0x0000
	openWebViewURLBytes    = 0x2000
	openWebViewExtraOffset = 0x2000
	openWebViewExtraBytes  = 0x0800
	openWebViewTypeOffset  = 0x2800
	openWebViewTypeBytes   = 0x0800
	openWebViewIDOffset    = 0x3000
	openWebViewIDBytes     = 0x0040

	openURLPayloadOffset = 0x0002
	openURLPayloadBytes  = 0x2800
	openDlgTypeOffset    = 0x0000

	userInfoJSONBytes = 0x1000

	webCtrlIDOffset     = 0x0000
	webCtrlIDBytes      = 0x0040
	webCtrlActionOffset = 0x0040
	webCtrlMethodOffset = 0x0044
	webCtrlMethodBytes  = 0x0400
	webCtrlParamsOffset = 0x0444
	webCtrlParamsBytes  = 0x0800
	webCtrlSeqOffset    = 0x0C44

	// Variable-length bridge frame layout (op 0x8D, 0x8E, 0x8F):
	// [+0x00..+0x0C) header
	// [+0x0C..+0x10) u32 bodyLen (= len(data) + 0xC9)
	// [+0x10..+0x14) u32 callbackId / seqId
	// [+0x14..+0x54) char[0x40] identifier
	// [+0x54..+0xD4) char[0x80] handlerName
	// [+0xD4..]      NUL-terminated data + trailing zero pad (frameLen = bodyLen + 0x11)
	jsBridgeHeaderOverhead = 0x11 // 12B frame header + 4B bodyLen + 1B frame NUL
	jsBridgeBodyFixed      = 0xC9 // 4B id + 64B identifier + 128B handlerName + 5B pad/NUL
	jsBridgeIDOffset       = 0x10
	jsBridgeIdentOffset    = 0x14
	jsBridgeHandlerOffset  = 0x54
	jsBridgeDataOffset     = 0xD4
)

func extraHasDeeplink(extra []byte) bool {
	if len(extra) == 0 {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(extra, &obj); err != nil {
		return false
	}
	raw, ok := obj["deeplink"]
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(string(raw))
	switch trimmed {
	case "", "null", "false", `""`, "0", `"0"`, `"false"`:
		return false
	default:
		return true
	}
}

// ParseOpenWebView decodes an op 0x77 webview request frame from gamePID.
func ParseOpenWebView(frame []byte, gamePID uint32) (OpenURLRequest, error) {
	if gamePID == 0 {
		return OpenURLRequest{}, fmt.Errorf("%w: client process id", ErrFrame)
	}
	if err := expect(frame, OpOpenWebView, OpenWebViewSize); err != nil {
		return OpenURLRequest{}, err
	}
	body := make([]byte, OpenWebViewSize-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	rawURL, ok := cString(body[openWebViewURLOffset : openWebViewURLOffset+openWebViewURLBytes])
	if !ok {
		return OpenURLRequest{}, fmt.Errorf("%w: webview URL", ErrFrame)
	}
	validURL, err := ValidateWebURL(string(rawURL))
	if err != nil {
		return OpenURLRequest{}, err
	}
	rawID, ok := cString(body[openWebViewIDOffset : openWebViewIDOffset+openWebViewIDBytes])
	if !ok || !utf8.Valid(rawID) || len(rawID) > MaxWebViewIDBytes {
		return OpenURLRequest{}, fmt.Errorf("%w: webview identifier", ErrFrame)
	}
	var extraCopy []byte
	if rawExtra, ok := cString(body[openWebViewExtraOffset : openWebViewExtraOffset+openWebViewExtraBytes]); ok && len(rawExtra) > 0 && utf8.Valid(rawExtra) {
		extraCopy = append([]byte(nil), rawExtra...)
	}
	var typeCopy []byte
	if rawType, ok := cString(body[openWebViewTypeOffset : openWebViewTypeOffset+openWebViewTypeBytes]); ok && len(rawType) > 0 && utf8.Valid(rawType) {
		typeCopy = append([]byte(nil), rawType...)
	}
	return OpenURLRequest{
		URL:                 []byte(validURL),
		ExtraJSON:           extraCopy,
		TypeJSON:            typeCopy,
		Identifier:          string(rawID),
		WebView:             true,
		OpenInSystemBrowser: extraHasDeeplink(extraCopy),
	}, nil
}

// ParseOpenURL decodes an op 0x10 OneSdk_OpenUrl frame from gamePID.
func ParseOpenURL(frame []byte, gamePID uint32) (OpenURLRequest, error) {
	if gamePID == 0 {
		return OpenURLRequest{}, fmt.Errorf("%w: client process id", ErrFrame)
	}
	if err := expect(frame, OpOpenURL, OpenURLSize); err != nil {
		return OpenURLRequest{}, err
	}
	body := make([]byte, OpenURLSize-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	rawURL, ok := cString(body[openURLPayloadOffset : openURLPayloadOffset+openURLPayloadBytes])
	if !ok {
		return OpenURLRequest{}, fmt.Errorf("%w: open URL", ErrFrame)
	}
	validURL, err := ValidateWebURL(string(rawURL))
	if err != nil {
		return OpenURLRequest{}, err
	}
	return OpenURLRequest{
		URL:                 []byte(validURL),
		WebView:             false,
		OpenInSystemBrowser: body[0] != 0,
		ShowTopBar:          body[1] != 0,
	}, nil
}

// ParseOpenDlg decodes an op 0x27 openDlgForGame frame from gamePID and
// returns its dialog type.
func ParseOpenDlg(frame []byte, gamePID uint32) (uint32, error) {
	if gamePID == 0 {
		return 0, fmt.Errorf("%w: client process id", ErrFrame)
	}
	if err := expect(frame, OpOpenDlg, OpenDlgSize); err != nil {
		return 0, err
	}
	var head [4]byte
	k := byte(gamePID)
	for i := range head {
		head[i] = frame[HeaderSize+openDlgTypeOffset+i] ^ k
	}
	return binary.LittleEndian.Uint32(head[:]), nil
}

// ParseGamesUserInfo decodes an op 0x73 setGamesUserInfo JSON frame from gamePID.
// Callers must wipe the returned slice after consuming it.
func ParseGamesUserInfo(frame []byte, gamePID uint32) ([]byte, error) {
	if gamePID == 0 {
		return nil, fmt.Errorf("%w: client process id", ErrFrame)
	}
	if err := expect(frame, OpSetGamesUserInfo, SetGamesUserInfoSize); err != nil {
		return nil, err
	}
	body := make([]byte, SetGamesUserInfoSize-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	raw, ok := cString(body[:userInfoJSONBytes])
	if !ok || len(raw) == 0 || !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, fmt.Errorf("%w: games user info", ErrFrame)
	}
	return append([]byte(nil), raw...), nil
}

// ParseActivitySetup decodes an op 0xA5 WMActivitySDK_setUpEx variable-length
// JSON frame from gamePID. Callers must wipe the returned slice after use.
func ParseActivitySetup(frame []byte, gamePID uint32) ([]byte, error) {
	if gamePID == 0 {
		return nil, fmt.Errorf("%w: client process id", ErrFrame)
	}
	h, err := ParseHeaderWithLimit(frame, MaxFrameSize)
	if err != nil {
		return nil, err
	}
	if h.Op != OpSetUpEx || h.Length < jsBridgeHeaderOverhead {
		return nil, fmt.Errorf("%w: operation %d with %d bytes", ErrFrame, h.Op, h.Length)
	}
	body := make([]byte, h.Length-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	jsonLen := binary.LittleEndian.Uint32(body[0:4])
	if int(jsonLen) > MaxWebJSONPayloadBytes || (int(jsonLen)+jsBridgeHeaderOverhead != h.Length && int(jsonLen)+jsBridgeHeaderOverhead-1 != h.Length) {
		return nil, fmt.Errorf("%w: activity setup length", ErrFrame)
	}
	raw, ok := cString(body[4:])
	if !ok || len(raw) == 0 || !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, fmt.Errorf("%w: activity setup json", ErrFrame)
	}
	return append([]byte(nil), raw...), nil
}

// ParseWebViewControl decodes an op 0x78 webview control / nativeToJs frame.
func ParseWebViewControl(frame []byte, gamePID uint32) (WebViewControl, error) {
	if gamePID == 0 {
		return WebViewControl{}, fmt.Errorf("%w: client process id", ErrFrame)
	}
	if err := expect(frame, OpWebViewControl, WebViewControlSize); err != nil {
		return WebViewControl{}, err
	}
	body := make([]byte, WebViewControlSize-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	rawID, ok := cString(body[webCtrlIDOffset : webCtrlIDOffset+webCtrlIDBytes])
	if !ok || !utf8.Valid(rawID) || len(rawID) > MaxWebViewIDBytes {
		return WebViewControl{}, fmt.Errorf("%w: webview control identifier", ErrFrame)
	}
	rawMethod, ok := cString(body[webCtrlMethodOffset : webCtrlMethodOffset+webCtrlMethodBytes])
	if !ok || !utf8.Valid(rawMethod) || len(rawMethod) > MaxWebMethodBytes {
		return WebViewControl{}, fmt.Errorf("%w: webview control method", ErrFrame)
	}
	var params []byte
	if rawParams, ok := cString(body[webCtrlParamsOffset : webCtrlParamsOffset+webCtrlParamsBytes]); ok && len(rawParams) > 0 && utf8.Valid(rawParams) {
		params = append([]byte(nil), rawParams...)
	}
	return WebViewControl{
		Identifier: string(rawID),
		Action:     int32(binary.LittleEndian.Uint32(body[webCtrlActionOffset:])),
		Method:     string(rawMethod),
		Params:     params,
		SeqID:      binary.LittleEndian.Uint32(body[webCtrlSeqOffset:]),
	}, nil
}

// ParseJSResponse decodes an op 0x8E sendResponseToJs variable-length frame.
func ParseJSResponse(frame []byte, gamePID uint32) (JSResponse, error) {
	if gamePID == 0 {
		return JSResponse{}, fmt.Errorf("%w: client process id", ErrFrame)
	}
	h, err := ParseHeaderWithLimit(frame, MaxFrameSize)
	if err != nil {
		return JSResponse{}, err
	}
	if h.Op != OpSendResponseToJS || h.Length < jsBridgeDataOffset+1 {
		return JSResponse{}, fmt.Errorf("%w: operation %d with %d bytes", ErrFrame, h.Op, h.Length)
	}
	body := make([]byte, h.Length-HeaderSize)
	defer zero(body)
	copy(body, frame[HeaderSize:])
	k := byte(gamePID)
	for i := range body {
		body[i] ^= k
	}
	bodyLen := binary.LittleEndian.Uint32(body[0:4])
	if bodyLen < 0xC5 || int(bodyLen)+jsBridgeHeaderOverhead != h.Length {
		return JSResponse{}, fmt.Errorf("%w: js response length", ErrFrame)
	}
	callbackID := binary.LittleEndian.Uint32(body[4:8])
	rawID, ok := cString(body[8 : 8+0x40])
	if !ok || !utf8.Valid(rawID) || len(rawID) > MaxWebViewIDBytes {
		return JSResponse{}, fmt.Errorf("%w: js response identifier", ErrFrame)
	}
	rawHandler, ok := cString(body[0x48 : 0x48+0x80])
	if !ok || !utf8.Valid(rawHandler) || len(rawHandler) > MaxWebHandlerNameBytes {
		return JSResponse{}, fmt.Errorf("%w: js response handler", ErrFrame)
	}
	rawData, ok := cString(body[0xC8:])
	if !ok || !utf8.Valid(rawData) || len(rawData) > MaxWebJSONPayloadBytes {
		return JSResponse{}, fmt.Errorf("%w: js response data", ErrFrame)
	}
	return JSResponse{
		CallbackID:  callbackID,
		Identifier:  string(rawID),
		HandlerName: string(rawHandler),
		Data:        append([]byte(nil), rawData...),
	}, nil
}

// ParsePipeResize decodes an un-XORed op 0x3EA buffer resize request.
func ParsePipeResize(frame []byte) (uint32, error) {
	if err := expect(frame, OpPipeResize, PipeResizeSize); err != nil {
		return 0, err
	}
	size := binary.LittleEndian.Uint32(frame[HeaderSize:])
	if size < HeaderSize || size > MaxResizedFrameSize {
		return 0, fmt.Errorf("%w: pipe resize bound", ErrFrame)
	}
	return size, nil
}

func buildWebViewEventPacket(op uint32, identifier string, hostPID uint32) ([]byte, error) {
	if hostPID == 0 {
		return nil, fmt.Errorf("%w: host process id", ErrValue)
	}
	if len(identifier) > MaxWebViewIDBytes || !utf8.ValidString(identifier) || strings.IndexByte(identifier, 0) >= 0 {
		return nil, fmt.Errorf("%w: webview identifier", ErrValue)
	}
	pkt := make([]byte, WebViewEventSize)
	putHeader(pkt, op)
	copy(pkt[HeaderSize:], identifier)
	obfuscate(pkt, hostPID)
	return pkt, nil
}

// BuildWebViewOpenedPacket encodes op 0x90 (opened) for hostPID.
func BuildWebViewOpenedPacket(identifier string, hostPID uint32) ([]byte, error) {
	return buildWebViewEventPacket(OpWebViewOpened, identifier, hostPID)
}

// BuildWebViewClosedPacket encodes op 0x91 (closed) for hostPID.
func BuildWebViewClosedPacket(identifier string, hostPID uint32) ([]byte, error) {
	return buildWebViewEventPacket(OpWebViewClosed, identifier, hostPID)
}

func buildJSBridgePacket(op uint32, id uint32, identifier, handlerName string, data []byte, hostPID uint32) ([]byte, error) {
	if hostPID == 0 {
		return nil, fmt.Errorf("%w: host process id", ErrValue)
	}
	if len(identifier) > MaxWebViewIDBytes || !utf8.ValidString(identifier) || strings.IndexByte(identifier, 0) >= 0 {
		return nil, fmt.Errorf("%w: webview identifier", ErrValue)
	}
	if len(handlerName) > MaxWebHandlerNameBytes || !utf8.ValidString(handlerName) || strings.IndexByte(handlerName, 0) >= 0 {
		return nil, fmt.Errorf("%w: js handler name", ErrValue)
	}
	if len(data) > MaxWebJSONPayloadBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%w: js payload", ErrValue)
	}
	bodyLen := len(data) + jsBridgeBodyFixed
	frameLen := bodyLen + jsBridgeHeaderOverhead
	if frameLen > MaxFrameSize {
		return nil, fmt.Errorf("%w: js frame size", ErrValue)
	}
	pkt := make([]byte, frameLen)
	putHeader(pkt, op)
	binary.LittleEndian.PutUint32(pkt[HeaderSize:], uint32(bodyLen))
	binary.LittleEndian.PutUint32(pkt[jsBridgeIDOffset:], id)
	copy(pkt[jsBridgeIdentOffset:jsBridgeIdentOffset+0x40], identifier)
	copy(pkt[jsBridgeHandlerOffset:jsBridgeHandlerOffset+0x80], handlerName)
	copy(pkt[jsBridgeDataOffset:], data)
	obfuscate(pkt, hostPID)
	return pkt, nil
}

// BuildJSCallGamePacket encodes an op 0x8D (JS -> Game custom call) WM_COPYDATA packet.
func BuildJSCallGamePacket(callbackID uint32, identifier, handlerName string, data []byte, hostPID uint32) ([]byte, error) {
	return buildJSBridgePacket(OpJSCallGame, callbackID, identifier, handlerName, data, hostPID)
}

// BuildNativeToJSRespPacket encodes an op 0x8F (JS -> Game nativeToJs response) WM_COPYDATA packet.
func BuildNativeToJSRespPacket(seqID uint32, identifier, handlerName string, data []byte, hostPID uint32) ([]byte, error) {
	return buildJSBridgePacket(OpNativeToJSResp, seqID, identifier, handlerName, data, hostPID)
}
