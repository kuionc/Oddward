// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	bitwardenCommandTimeout = 15 * time.Second
	bitwardenUnlockTimeout  = 60 * time.Second
	bitwardenItemName       = "Oddward Accounts Master Key"
	bitwardenNoteHeader     = "oddward-accounts-master-key-v1"
	bitwardenFieldName      = "masterKey"
)

type bitwardenBackend struct {
	path     string
	prompt   PasswordPrompt
	session  string
	unlocked bool
}

func findBitwardenCLI() (string, error) {
	return exec.LookPath("bw")
}

func newBitwardenBackend(path string, prompt PasswordPrompt) *bitwardenBackend {
	return &bitwardenBackend{path: path, prompt: prompt, session: os.Getenv("BW_SESSION")}
}

func (b *bitwardenBackend) StorageKind() string    { return "bitwarden" }
func (b *bitwardenBackend) ProtectionKind() string { return protectionKindBitwarden }

func (b *bitwardenBackend) env(withSession bool) []string {
	var env []string
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "BW_SESSION=") {
			continue
		}
		env = append(env, entry)
	}
	if withSession && b.session != "" {
		env = append(env, "BW_SESSION="+b.session)
	}
	return env
}

func (b *bitwardenBackend) run(ctx context.Context, stdin []byte, withSession bool, args ...string) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, bitwardenCommandTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, b.path, args...)
	cmd.Env = b.env(withSession)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	// Never capture stderr: a CLI error must not echo vault data or passwords.
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		clear(out.Bytes())
		return nil, fmt.Errorf("bw %s failed: %v", args[0], err)
	}
	return out.Bytes(), nil
}

func (b *bitwardenBackend) runDiscard(ctx context.Context, stdin []byte, withSession bool, args ...string) error {
	out, err := b.run(ctx, stdin, withSession, args...)
	clear(out)
	return err
}

func (b *bitwardenBackend) status(ctx context.Context) (string, error) {
	out, err := b.run(ctx, nil, true, "status")
	if err != nil {
		return "", err
	}
	defer clear(out)
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var raw string
		if json.Unmarshal(trimmed, &raw) == nil {
			return raw, nil
		}
	}
	var st struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(trimmed, &st); err != nil {
		return "", errors.New("bw status returned unrecognized output")
	}
	return st.Status, nil
}

func (b *bitwardenBackend) ensureSession(ctx context.Context) error {
	if b.unlocked {
		return nil
	}
	status, err := b.status(ctx)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrKeyUnavailable, err)
	}
	switch status {
	case "unlocked":
		if b.session == "" {
			return fmt.Errorf("%w: Bitwarden CLI reports unlocked without a session; run bw unlock", ErrKeyUnavailable)
		}
		b.unlocked = true
		return nil
	case "locked":
		if b.prompt == nil {
			return fmt.Errorf("%w: Bitwarden vault is locked and no unlock prompt is available", ErrKeyUnavailable)
		}
		password, err := b.prompt(ctx)
		if err != nil {
			return fmt.Errorf("%w: %w: Bitwarden unlock cancelled: %v", ErrKeyUnavailable, errKeyCancelled, err)
		}
		if password == "" {
			return fmt.Errorf("%w: %w: Bitwarden unlock cancelled", ErrKeyUnavailable, errKeyCancelled)
		}
		session, err := b.unlock(ctx, password)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrKeyUnavailable, err)
		}
		b.session = session
		b.unlocked = true
		return nil
	case "unauthenticated":
		return fmt.Errorf("%w: Bitwarden CLI is not logged in; run bw login first", ErrKeyUnavailable)
	default:
		return fmt.Errorf("%w: Bitwarden CLI status is %q", ErrKeyUnavailable, status)
	}
}

// unlock runs bw unlock with the master password supplied through a pipe
// descriptor. The password never appears in argv, the environment or a file.
func (b *bitwardenBackend) unlock(ctx context.Context, password string) (string, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	payload := append([]byte(password), '\n')
	written := make(chan struct{})
	go func() {
		_, _ = w.Write(payload)
		clear(payload)
		_ = w.Close()
		close(written)
	}()
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, bitwardenUnlockTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, b.path, "unlock", "--raw", "--passwordfile", "/proc/self/fd/3")
	cmd.Env = b.env(false)
	cmd.ExtraFiles = []*os.File{r}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	runErr := cmd.Run()
	r.Close()
	<-written
	if runErr != nil {
		clear(out.Bytes())
		return "", fmt.Errorf("bw unlock failed: %v", runErr)
	}
	token := strings.TrimSpace(out.String())
	clear(out.Bytes())
	if token == "" {
		return "", errors.New("bw unlock returned an empty session")
	}
	return token, nil
}

type bwListItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type int    `json:"type"`
}

func (b *bitwardenBackend) findItem(ctx context.Context) (string, error) {
	out, err := b.run(ctx, nil, true, "list", "items", "--search", bitwardenItemName)
	if err != nil {
		return "", err
	}
	defer clear(out)
	var items []bwListItem
	if err := json.Unmarshal(out, &items); err != nil {
		return "", errors.New("bw list items returned invalid JSON")
	}
	for _, item := range items {
		if item.Name == bitwardenItemName && item.Type == 2 && item.ID != "" {
			return item.ID, nil
		}
	}
	return "", nil
}

func encodeBitwardenKey(key []byte) string {
	return bitwardenNoteHeader + "\n" + base64.StdEncoding.EncodeToString(key)
}

// encodeBitwardenRequest encodes a JSON create/edit request the way the
// Bitwarden CLI expects it on standard input: base64 of the JSON document.
func encodeBitwardenRequest(payload []byte) []byte {
	encoded := make([]byte, base64.StdEncoding.EncodedLen(len(payload)))
	base64.StdEncoding.Encode(encoded, payload)
	return encoded
}

func decodeBitwardenKey(notes string) ([]byte, bool) {
	lines := strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n")
	if len(lines) >= 2 && strings.TrimSpace(lines[0]) == bitwardenNoteHeader {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
		if err != nil {
			return nil, false
		}
		return key, true
	}
	return nil, false
}

func extractBitwardenKey(item map[string]any) ([]byte, bool) {
	if notes, ok := item["notes"].(string); ok {
		if key, ok := decodeBitwardenKey(notes); ok {
			return key, true
		}
	}
	if fields, ok := item["fields"].([]any); ok {
		for _, raw := range fields {
			field, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			name, _ := field["name"].(string)
			if name != bitwardenFieldName {
				continue
			}
			value, _ := field["value"].(string)
			key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
			if err == nil {
				return key, true
			}
		}
	}
	return nil, false
}

func (b *bitwardenBackend) fetchItem(ctx context.Context, id string) (map[string]any, error) {
	out, err := b.run(ctx, nil, true, "get", "item", id)
	if err != nil {
		return nil, err
	}
	defer clear(out)
	var item map[string]any
	if err := json.Unmarshal(out, &item); err != nil {
		return nil, errors.New("bw get item returned invalid JSON")
	}
	return item, nil
}

func (b *bitwardenBackend) getItem(ctx context.Context, id string) (map[string]any, []byte, error) {
	item, err := b.fetchItem(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	key, ok := extractBitwardenKey(item)
	if !ok {
		return nil, nil, errors.New("Bitwarden master key item has no usable key")
	}
	return item, key, nil
}

func (b *bitwardenBackend) Load(ctx context.Context) ([]byte, bool, error) {
	if err := b.ensureSession(ctx); err != nil {
		return nil, false, err
	}
	id, err := b.findItem(ctx)
	if err != nil {
		return nil, false, err
	}
	if id == "" {
		return nil, false, nil
	}
	_, key, err := b.getItem(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if len(key) != masterKeySize {
		clear(key)
		return nil, false, fmt.Errorf("Bitwarden master key item holds %d bytes, want %d", len(key), masterKeySize)
	}
	return key, true, nil
}

func (b *bitwardenBackend) Store(ctx context.Context, key []byte) error {
	if err := b.ensureSession(ctx); err != nil {
		return err
	}
	notes := encodeBitwardenKey(key)
	id, err := b.findItem(ctx)
	if err != nil {
		return err
	}
	if id != "" {
		// Editing repairs an existing item even when its old notes or field
		// were damaged, so only the raw item is needed here.
		item, err := b.fetchItem(ctx, id)
		if err != nil {
			return err
		}
		item["notes"] = notes
		payload, err := json.Marshal(item)
		if err != nil {
			return err
		}
		defer clear(payload)
		request := encodeBitwardenRequest(payload)
		defer clear(request)
		return b.runDiscard(ctx, request, true, "edit", "item", id)
	}
	item := map[string]any{
		"organizationId": nil,
		"folderId":       nil,
		"type":           2,
		"name":           bitwardenItemName,
		"notes":          notes,
		"favorite":       false,
		"reprompt":       0,
		"secureNote":     map[string]any{"type": 0},
		"fields":         []any{},
	}
	payload, err := json.Marshal(item)
	if err != nil {
		return err
	}
	defer clear(payload)
	request := encodeBitwardenRequest(payload)
	defer clear(request)
	return b.runDiscard(ctx, request, true, "create", "item")
}

func newBitwardenProtector(ctx context.Context, path string, prompt PasswordPrompt) (KeyProtector, error) {
	return newBackendProtector(ctx, newBitwardenBackend(path, prompt))
}
