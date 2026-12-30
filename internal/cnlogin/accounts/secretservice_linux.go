// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	secretServiceDest         = "org.freedesktop.secrets"
	secretServicePath         = dbus.ObjectPath("/org/freedesktop/secrets")
	secretServiceInterface    = "org.freedesktop.Secret.Service"
	secretCollectionInterface = "org.freedesktop.Secret.Collection"
	secretItemInterface       = "org.freedesktop.Secret.Item"
	secretPromptInterface     = "org.freedesktop.Secret.Prompt"
	secretItemLabel           = "Oddward accounts master key"
	secretItemVersion         = "1"
	secretPromptTimeout       = 5 * time.Minute
	secretServiceDialTimeout  = 15 * time.Second
)

var secretServiceAttrs = map[string]string{
	"xdg:schema":  "org.oddward.Accounts.MasterKey",
	"application": "oddward",
	"purpose":     "accounts-master-key",
	"version":     secretItemVersion,
}

// dbusSecret matches the Secret Service (oayays) structure.
type dbusSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type secretServiceClient interface {
	OpenSession(ctx context.Context) (dbus.ObjectPath, error)
	ReadAlias(ctx context.Context, alias string) (dbus.ObjectPath, error)
	SearchItems(ctx context.Context, attrs map[string]string) (unlocked, locked []dbus.ObjectPath, err error)
	Unlock(ctx context.Context, paths []dbus.ObjectPath) ([]dbus.ObjectPath, error)
	GetSecret(ctx context.Context, item, session dbus.ObjectPath) ([]byte, error)
	CreateItem(ctx context.Context, collection dbus.ObjectPath, props map[string]dbus.Variant, secret dbusSecret) (dbus.ObjectPath, error)
	Close() error
}

type dbusSecretService struct {
	conn *dbus.Conn
}

// dialSecretService connects to the existing session bus without spawning
// dbus-launch. The connection is tied to ctx, and a bounded handshake keeps a
// hanging bus socket or authentication exchange from blocking a probe or
// startup indefinitely.
func dialSecretService(ctx context.Context) (secretServiceClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		if err := conn.Auth(nil); err != nil {
			done <- err
			return
		}
		done <- conn.Hello()
	}()
	timer := time.NewTimer(secretServiceDialTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return &dbusSecretService{conn: conn}, nil
	case <-timer.C:
		_ = conn.Close()
		return nil, errors.New("secret service session bus handshake timed out")
	case <-ctx.Done():
		_ = conn.Close()
		return nil, ctx.Err()
	}
}

func (c *dbusSecretService) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *dbusSecretService) call(ctx context.Context, dest string, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	return c.conn.Object(dest, path).CallWithContext(ctx, method, 0, args...)
}

func (c *dbusSecretService) waitPrompt(ctx context.Context, prompt dbus.ObjectPath) (dbus.Variant, error) {
	if prompt == "" || prompt == "/" {
		return dbus.Variant{}, nil
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, secretPromptTimeout)
		defer cancel()
	}
	opts := []dbus.MatchOption{
		dbus.WithMatchInterface(secretPromptInterface),
		dbus.WithMatchMember("Completed"),
		dbus.WithMatchObjectPath(prompt),
	}
	if err := c.conn.AddMatchSignalContext(ctx, opts...); err != nil {
		return dbus.Variant{}, fmt.Errorf("%w: prompt match: %v", ErrKeyUnavailable, err)
	}
	defer func() { _ = c.conn.RemoveMatchSignal(opts...) }()
	signals := make(chan *dbus.Signal, 4)
	c.conn.Signal(signals)
	defer c.conn.RemoveSignal(signals)
	call := c.call(ctx, secretServiceDest, prompt, secretPromptInterface+".Prompt", "")
	if call.Err != nil {
		return dbus.Variant{}, fmt.Errorf("%w: prompt: %v", ErrKeyUnavailable, call.Err)
	}
	for {
		select {
		case <-ctx.Done():
			return dbus.Variant{}, fmt.Errorf("%w: prompt dismissed: %v", ErrKeyUnavailable, ctx.Err())
		case sig, ok := <-signals:
			if !ok {
				return dbus.Variant{}, fmt.Errorf("%w: prompt signal channel closed", ErrKeyUnavailable)
			}
			if sig.Path != prompt || len(sig.Body) == 0 {
				continue
			}
			dismissed, _ := sig.Body[0].(bool)
			if dismissed {
				return dbus.Variant{}, fmt.Errorf("%w: %w: prompt dismissed", ErrKeyUnavailable, errKeyCancelled)
			}
			var result dbus.Variant
			if len(sig.Body) > 1 {
				if v, ok := sig.Body[1].(dbus.Variant); ok {
					result = v
				} else {
					result = dbus.MakeVariant(sig.Body[1])
				}
			}
			return result, nil
		}
	}
}

func (c *dbusSecretService) OpenSession(ctx context.Context) (dbus.ObjectPath, error) {
	var (
		output  dbus.Variant
		session dbus.ObjectPath
	)
	call := c.call(ctx, secretServiceDest, secretServicePath, secretServiceInterface+".OpenSession", "plain", dbus.MakeVariant(""))
	if call.Err != nil {
		return "", call.Err
	}
	if err := call.Store(&output, &session); err != nil {
		return "", err
	}
	if session == "" || session == "/" {
		return "", errors.New("secret service returned no session")
	}
	return session, nil
}

func (c *dbusSecretService) ReadAlias(ctx context.Context, alias string) (dbus.ObjectPath, error) {
	var collection dbus.ObjectPath
	call := c.call(ctx, secretServiceDest, secretServicePath, secretServiceInterface+".ReadAlias", alias)
	if call.Err != nil {
		return "", call.Err
	}
	if err := call.Store(&collection); err != nil {
		return "", err
	}
	return collection, nil
}

func (c *dbusSecretService) SearchItems(ctx context.Context, attrs map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, error) {
	var (
		unlocked []dbus.ObjectPath
		locked   []dbus.ObjectPath
	)
	call := c.call(ctx, secretServiceDest, secretServicePath, secretServiceInterface+".SearchItems", attrs)
	if call.Err != nil {
		return nil, nil, call.Err
	}
	if err := call.Store(&unlocked, &locked); err != nil {
		return nil, nil, err
	}
	return unlocked, locked, nil
}

func (c *dbusSecretService) Unlock(ctx context.Context, paths []dbus.ObjectPath) ([]dbus.ObjectPath, error) {
	var (
		unlocked []dbus.ObjectPath
		prompt   dbus.ObjectPath
	)
	call := c.call(ctx, secretServiceDest, secretServicePath, secretServiceInterface+".Unlock", paths)
	if call.Err != nil {
		return nil, call.Err
	}
	if err := call.Store(&unlocked, &prompt); err != nil {
		return nil, err
	}
	result, err := c.waitPrompt(ctx, prompt)
	if err != nil {
		return nil, err
	}
	if result.Value() != nil {
		var prompted []dbus.ObjectPath
		if err := result.Store(&prompted); err == nil {
			unlocked = append(unlocked, prompted...)
		}
	}
	return unlocked, nil
}

func (c *dbusSecretService) GetSecret(ctx context.Context, item, session dbus.ObjectPath) ([]byte, error) {
	var secret dbusSecret
	call := c.call(ctx, secretServiceDest, item, secretItemInterface+".GetSecret", session)
	if call.Err != nil {
		return nil, call.Err
	}
	if err := call.Store(&secret); err != nil {
		return nil, err
	}
	value := append([]byte(nil), secret.Value...)
	clear(secret.Value)
	return value, nil
}

func (c *dbusSecretService) CreateItem(ctx context.Context, collection dbus.ObjectPath, props map[string]dbus.Variant, secret dbusSecret) (dbus.ObjectPath, error) {
	var (
		item   dbus.ObjectPath
		prompt dbus.ObjectPath
	)
	call := c.call(ctx, secretServiceDest, collection, secretCollectionInterface+".CreateItem", props, secret, true)
	if call.Err != nil {
		return "", call.Err
	}
	if err := call.Store(&item, &prompt); err != nil {
		return "", err
	}
	result, err := c.waitPrompt(ctx, prompt)
	if err != nil {
		return "", err
	}
	if result.Value() != nil {
		if path, ok := promptObjectPath(result); ok {
			item = path
		}
	}
	if item == "" || item == "/" {
		return "", errors.New("secret service returned no item")
	}
	return item, nil
}

func promptObjectPath(result dbus.Variant) (dbus.ObjectPath, bool) {
	var path dbus.ObjectPath
	if err := result.Store(&path); err == nil && path != "" && path != "/" {
		return path, true
	}
	var paths []dbus.ObjectPath
	if err := result.Store(&paths); err == nil && len(paths) > 0 && paths[0] != "" && paths[0] != "/" {
		return paths[0], true
	}
	return "", false
}

type secretServiceBackend struct {
	dial  func(context.Context) (secretServiceClient, error)
	attrs map[string]string
}

func newSecretServiceBackend() *secretServiceBackend {
	return &secretServiceBackend{dial: dialSecretService, attrs: secretServiceAttrs}
}

func (b *secretServiceBackend) StorageKind() string    { return "secret-service" }
func (b *secretServiceBackend) ProtectionKind() string { return protectionKindSecretService }

func (b *secretServiceBackend) client(ctx context.Context) (secretServiceClient, error) {
	if b.dial == nil {
		return nil, fmt.Errorf("%w: secret service dialect unavailable", ErrKeyUnavailable)
	}
	client, err := b.dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: session bus: %v", ErrKeyUnavailable, err)
	}
	return client, nil
}

func (b *secretServiceBackend) Load(ctx context.Context) ([]byte, bool, error) {
	client, err := b.client(ctx)
	if err != nil {
		return nil, false, err
	}
	defer client.Close()
	session, err := client.OpenSession(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("%w: open secret service session: %v", ErrKeyUnavailable, err)
	}
	unlocked, locked, err := client.SearchItems(ctx, b.attrs)
	if err != nil {
		return nil, false, fmt.Errorf("%w: search secret service: %v", ErrKeyUnavailable, err)
	}
	if len(unlocked) == 0 && len(locked) > 0 {
		unlocked, err = client.Unlock(ctx, locked)
		if err != nil {
			if errors.Is(err, ErrKeyUnavailable) {
				return nil, false, err
			}
			return nil, false, fmt.Errorf("%w: unlock secret service item: %v", ErrKeyUnavailable, err)
		}
	}
	if len(unlocked) == 0 {
		return nil, false, nil
	}
	value, err := client.GetSecret(ctx, unlocked[0], session)
	if err != nil {
		return nil, false, fmt.Errorf("%w: read secret service item: %v", ErrKeyUnavailable, err)
	}
	return value, true, nil
}

func (b *secretServiceBackend) Store(ctx context.Context, key []byte) error {
	client, err := b.client(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.OpenSession(ctx)
	if err != nil {
		return fmt.Errorf("%w: open secret service session: %v", ErrKeyUnavailable, err)
	}
	collection, err := client.ReadAlias(ctx, "default")
	if err != nil {
		return fmt.Errorf("%w: read default secret service collection: %v", ErrKeyUnavailable, err)
	}
	if collection == "" || collection == "/" {
		return fmt.Errorf("%w: secret service has no default collection", ErrKeyUnavailable)
	}
	if _, err := client.Unlock(ctx, []dbus.ObjectPath{collection}); err != nil {
		if errors.Is(err, ErrKeyUnavailable) {
			return err
		}
		return fmt.Errorf("%w: unlock default secret service collection: %v", ErrKeyUnavailable, err)
	}
	props := map[string]dbus.Variant{
		"org.freedesktop.Secret.Item.Label":      dbus.MakeVariant(secretItemLabel),
		"org.freedesktop.Secret.Item.Attributes": dbus.MakeVariant(b.attrs),
	}
	secret := dbusSecret{
		Session:     session,
		Parameters:  []byte{},
		Value:       append([]byte(nil), key...),
		ContentType: "application/octet-stream",
	}
	if _, err := client.CreateItem(ctx, collection, props, secret); err != nil {
		if errors.Is(err, ErrKeyUnavailable) {
			return err
		}
		return fmt.Errorf("%w: create secret service item: %v", ErrKeyUnavailable, err)
	}
	return nil
}

func newSecretServiceProtector(ctx context.Context) (KeyProtector, error) {
	return newBackendProtector(ctx, newSecretServiceBackend())
}
