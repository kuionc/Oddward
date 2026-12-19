// SPDX-License-Identifier: GPL-3.0-or-later

package voicepack

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"errors"
	"unicode/utf8"
)

const (
	resConfigKey    = "g1XOq7PPbxoNiVZ2QEsmblMgGsMOpQBp"
	gameSettingsKey = "1zh6IOlIohrR88UNPjiLisrkWACUQYuz"
	splitSuffix     = "|SPLIT|"
)

var errCryptoFormat = errors.New("格式校验失败")

func validAES256Key(key string) bool {
	return len(key) == 32
}

func containsASCIIWhitespace(b []byte) bool {
	for _, c := range b {
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f' {
			return true
		}
	}
	return false
}

func decryptLineECB(key string, encoded []byte) ([]byte, error) {
	if !validAES256Key(key) || len(encoded) == 0 || containsASCIIWhitespace(encoded) {
		return nil, errCryptoFormat
	}
	decodedLen := base64.StdEncoding.DecodedLen(len(encoded))
	ciphertext := make([]byte, decodedLen)
	n, err := base64.StdEncoding.Strict().Decode(ciphertext, encoded)
	if err != nil || n == 0 || n%aes.BlockSize != 0 {
		return nil, errCryptoFormat
	}
	ciphertext = ciphertext[:n]
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, errCryptoFormat
	}
	plain := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += aes.BlockSize {
		block.Decrypt(plain[i:i+aes.BlockSize], ciphertext[i:i+aes.BlockSize])
	}
	unpadded, err := pkcs7Unpad(plain, aes.BlockSize)
	if err != nil {
		return nil, errCryptoFormat
	}
	if !bytes.HasSuffix(unpadded, []byte(splitSuffix)) {
		return nil, errCryptoFormat
	}
	content := unpadded[:len(unpadded)-len(splitSuffix)]
	if !utf8.Valid(content) {
		return nil, errCryptoFormat
	}
	return content, nil
}

func encryptLineECB(key, plaintext string) (string, error) {
	if !validAES256Key(key) || !utf8.ValidString(plaintext) {
		return "", errCryptoFormat
	}
	raw := make([]byte, len(plaintext)+len(splitSuffix))
	copy(raw, plaintext)
	copy(raw[len(plaintext):], splitSuffix)
	return encryptRawECB(key, raw)
}

func encryptRawECB(key string, raw []byte) (string, error) {
	if !validAES256Key(key) {
		return "", errCryptoFormat
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", errCryptoFormat
	}
	padded := pkcs7Pad(raw, aes.BlockSize)
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], padded[i:i+aes.BlockSize])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errCryptoFormat
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > blockSize || pad > len(data) {
		return nil, errCryptoFormat
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errCryptoFormat
		}
	}
	return data[:len(data)-pad], nil
}

// EncodeResConfig 按 resconfig.data 格式编码 JSON 明文（用于生成合成夹具）。
func EncodeResConfig(plaintextJSON []byte) ([]byte, error) {
	enc, err := encryptLineECB(resConfigKey, string(plaintextJSON))
	if err != nil {
		return nil, err
	}
	return []byte(enc), nil
}

// EncodeGameUserSettings 按 GameUserSettings.ini 格式逐行编码（用于生成合成夹具）。
func EncodeGameUserSettings(lines []string, lineSep string, trailingNewline bool) ([]byte, error) {
	if lineSep != "\r\n" && lineSep != "\n" {
		return nil, errCryptoFormat
	}
	var buf bytes.Buffer
	for i, line := range lines {
		enc, err := encryptLineECB(gameSettingsKey, line)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			buf.WriteString(lineSep)
		}
		buf.WriteString(enc)
	}
	if trailingNewline && len(lines) > 0 {
		buf.WriteString(lineSep)
	}
	return buf.Bytes(), nil
}
