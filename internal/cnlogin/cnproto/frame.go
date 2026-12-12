// SPDX-License-Identifier: GPL-3.0-or-later

package cnproto

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// CN service constants.
const (
	// AppID is the CN application id.
	AppID = 1289
	// AppIDString is AppID as it appears in IPC strings and HTTP fields.
	AppIDString = "1289"
	// Platform is the PC platform id sent in op 2 and HTTP requests.
	Platform = 4
	// ChannelID is the CN channel id sent in op 2 and HTTP requests.
	ChannelID = 9
	// ServiceSDKVersion is the HTTP sdkVersion, independent of the bridge IPC version.
	ServiceSDKVersion = "5.159.0"
	// ConfigName is the configuration name the bridge registers in op 0.
	ConfigName = "oneSdkConfig.config"
	// CopyDataTag is COPYDATASTRUCT.dwData for every host-to-game packet ("wmgp").
	CopyDataTag = 0x70676D77
)

// wParam values of the registered "<class>.Notify" window message.
const (
	// NotifyLogin asks the host to log in.
	NotifyLogin = 1
	// NotifyLogout reports an in-game logout.
	NotifyLogout = 4
	// NotifyGeometry is a game window geometry hint (payload not interpreted).
	NotifyGeometry = 14
)

// Frame layout constants.
const (
	// Magic is the little-endian u32 at offset 0 of every frame ("1sdk").
	Magic = 0x6B647331
	// HeaderSize is the plain header (magic, op, length); bodies start here.
	HeaderSize = 12
	// MaxFrameSize bounds any frame received or sent.
	MaxFrameSize = 65536
	// MaxResizedFrameSize caps dynamic pipe buffer growth requested by OpPipeResize.
	MaxResizedFrameSize = 4 << 20
	// MaxWebURLBytes bounds validated in-game web event URLs.
	MaxWebURLBytes = 8192
	// MaxWebViewIDBytes bounds the NUL-terminated webview identifier in op 0x77/0x90/0x91.
	MaxWebViewIDBytes = 63
	// MaxWebHandlerNameBytes bounds the NUL-terminated JS handler name in op 0x8D/0x8E/0x8F.
	MaxWebHandlerNameBytes = 127
	// MaxWebMethodBytes bounds the NUL-terminated method name in op 0x78.
	MaxWebMethodBytes = 1023
	// MaxWebJSONPayloadBytes bounds variable-length JSON payloads exchanged for web events.
	MaxWebJSONPayloadBytes = 48 << 10
	// ComplianceProtocolURL is the official compliance page opened for op 0x27 dlgType 5.
	ComplianceProtocolURL = "https://safestatic.games.laohu.com/www/protocolList.html"
)

// Operations.
const (
	// OpRegister is the client registration frame from the game.
	OpRegister = 0
	// OpLoginResult is the login identity packet sent to the game.
	OpLoginResult = 2
	// OpOpenURL asks the host to open a URL in the browser (OneSdk_OpenUrl).
	OpOpenURL = 0x10
	// OpOpenDlg asks the host to open a built-in dialog (e.g. compliance page).
	OpOpenDlg = 0x27
	// OpQuery is a game query (antifatigue) over the pipe.
	OpQuery = 40
	// OpQueryReply answers an OpQuery via WM_COPYDATA.
	OpQueryReply = 49
	// OpSetGamesUserInfo pushes logged-in player/role JSON for web event context.
	OpSetGamesUserInfo = 0x73
	// OpShowActivityByType requests an activity lookup by type (VMProtected host API).
	OpShowActivityByType = 0x76
	// OpOpenWebView asks the host to open an activity/survey web page with a URL.
	OpOpenWebView = 0x77
	// OpWebViewControl controls an open webview (close/show/hide/frame/nativeToJs/nav).
	OpWebViewControl = 0x78
	// OpShowActivityByTypes requests an activity lookup by types (VMProtected host API).
	OpShowActivityByTypes = 0x8A
	// OpJSCallGame forwards a web page JS->Native custom call to the game via WM_COPYDATA.
	OpJSCallGame = 0x8D
	// OpSendResponseToJS returns the game's async reply to an OpJSCallGame call.
	OpSendResponseToJS = 0x8E
	// OpNativeToJSResp returns the web page's reply to an OpWebViewControl nativeToJs call.
	OpNativeToJSResp = 0x8F
	// OpWebViewOpened notifies the game via WM_COPYDATA that a webview opened.
	OpWebViewOpened = 0x90
	// OpWebViewClosed notifies the game via WM_COPYDATA that a webview closed.
	OpWebViewClosed = 0x91
	// OpSetUpEx passes activity SDK setup metadata JSON from the game.
	OpSetUpEx = 0xA5
	// OpEnvInit is the environment initialization request from the game.
	OpEnvInit = 1000
	// OpEnvReply answers OpEnvInit on the pipe.
	OpEnvReply = 1001
	// OpPipeResize tells the host (plain, un-XORed) to resize its pipe read buffer.
	OpPipeResize = 0x3EA
	// OpExtraInfo carries the extended login information, sent before OpLoginResult.
	OpExtraInfo = 0x40D
)

// Fixed frame sizes and control enums.
const (
	// EnvInitSize is the size of an op 1000 request.
	EnvInitSize = 796
	// EnvReplySize is the size of an op 1001 reply.
	EnvReplySize = 0x1624
	// RegistrationSize is the size of an op 0 registration.
	RegistrationSize = 1244
	// OpenURLSize is the size of an op 0x10 request.
	OpenURLSize = 0x2810
	// OpenDlgSize is the size of an op 0x27 request.
	OpenDlgSize = 0x210
	// QuerySize is the size of an op 40 query.
	QuerySize = 0x214
	// SetGamesUserInfoSize is the size of an op 0x73 player/role info frame.
	SetGamesUserInfoSize = 0x100C
	// OpenWebViewSize is the size of an op 0x77 request.
	OpenWebViewSize = 0x3050
	// WebViewControlSize is the size of an op 0x78 control frame.
	WebViewControlSize = 0x0C54
	// WebViewEventSize is the size of an op 0x90 / 0x91 lifecycle reply.
	WebViewEventSize = 0x4C
	// PipeResizeSize is the size of an op 0x3EA pipe resize request.
	PipeResizeSize = 0x10
	// LoginResultSize is the size of an op 2 packet.
	LoginResultSize = 0x594
	// DlgComplianceWebView is the op 0x27 dlgType for opening the compliance protocol page.
	DlgComplianceWebView uint32 = 5

	// OpWebViewControl (op 0x78) action enum values.
	WebActionClose       int32 = 0
	WebActionShow        int32 = 1
	WebActionHide        int32 = 2
	WebActionUpdateFrame int32 = 3
	WebActionNativeToJS  int32 = 4
	WebActionBack        int32 = 5
	WebActionForward     int32 = 6
	WebActionReload      int32 = 7
	WebActionBrowser     int32 = 8
)

var (
	// ErrFrame reports a frame whose header or shape does not match the protocol.
	ErrFrame = errors.New("cnproto: unexpected SDK frame")
	// ErrValue reports an input value that does not fit its protocol field.
	ErrValue = errors.New("cnproto: value does not fit the SDK protocol")
)

// Header is the plain 12-byte frame header.
type Header struct {
	// Op is the operation code.
	Op uint32
	// Length is the total frame length including the header.
	Length int
}

// ParseHeader validates the generic header of a received frame: at least
// HeaderSize bytes, at most MaxFrameSize, Magic, and a length field equal to
// len(frame).
func ParseHeader(frame []byte) (Header, error) {
	return ParseHeaderWithLimit(frame, MaxFrameSize)
}

// ParseHeaderWithLimit validates a received frame header up to maxSize bytes.
func ParseHeaderWithLimit(frame []byte, maxSize int) (Header, error) {
	if maxSize < HeaderSize || maxSize > MaxResizedFrameSize {
		maxSize = MaxFrameSize
	}
	if len(frame) < HeaderSize || len(frame) > maxSize {
		return Header{}, fmt.Errorf("%w: frame size", ErrFrame)
	}
	if binary.LittleEndian.Uint32(frame) != Magic {
		return Header{}, fmt.Errorf("%w: header magic", ErrFrame)
	}
	if binary.LittleEndian.Uint32(frame[8:]) != uint32(len(frame)) {
		return Header{}, fmt.Errorf("%w: header length", ErrFrame)
	}
	return Header{Op: binary.LittleEndian.Uint32(frame[4:]), Length: len(frame)}, nil
}

// expect checks the header plus an exact operation and size.
func expect(frame []byte, op uint32, size int) error {
	h, err := ParseHeader(frame)
	if err != nil {
		return err
	}
	if h.Op != op || h.Length != size {
		return fmt.Errorf("%w: operation %d with %d bytes", ErrFrame, h.Op, h.Length)
	}
	return nil
}

func putHeader(b []byte, op uint32) {
	binary.LittleEndian.PutUint32(b, Magic)
	binary.LittleEndian.PutUint32(b[4:], op)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(b)))
}

// obfuscate XORs everything after the header with the PID's low byte.
func obfuscate(b []byte, pid uint32) {
	key := byte(pid)
	for i := HeaderSize; i < len(b); i++ {
		b[i] ^= key
	}
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
