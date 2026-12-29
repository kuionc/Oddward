// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package accounts

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

type fakeSecretClient struct {
	searchUnlocked    []dbus.ObjectPath
	searchLocked      []dbus.ObjectPath
	unlocked          []dbus.ObjectPath
	unlockErr         error
	value             []byte
	session           dbus.ObjectPath
	gotSecret         bool
	createdProps      map[string]dbus.Variant
	createdSecret     dbusSecret
	createdCollection dbus.ObjectPath
	closed            bool
}

func (f *fakeSecretClient) OpenSession(context.Context) (dbus.ObjectPath, error) {
	if f.session == "" {
		f.session = dbus.ObjectPath("/org/freedesktop/secrets/session/s1")
	}
	return f.session, nil
}
func (f *fakeSecretClient) ReadAlias(_ context.Context, alias string) (dbus.ObjectPath, error) {
	if alias != "default" {
		return "", errors.New("unexpected alias")
	}
	return dbus.ObjectPath("/org/freedesktop/secrets/collection/login"), nil
}
func (f *fakeSecretClient) SearchItems(context.Context, map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, error) {
	return f.searchUnlocked, f.searchLocked, nil
}
func (f *fakeSecretClient) Unlock(context.Context, []dbus.ObjectPath) ([]dbus.ObjectPath, error) {
	if f.unlockErr != nil {
		return nil, f.unlockErr
	}
	f.searchUnlocked = f.unlocked
	return f.unlocked, nil
}
func (f *fakeSecretClient) GetSecret(_ context.Context, _ dbus.ObjectPath, _ dbus.ObjectPath) ([]byte, error) {
	f.gotSecret = true
	return f.value, nil
}
func (f *fakeSecretClient) CreateItem(_ context.Context, collection dbus.ObjectPath, props map[string]dbus.Variant, secret dbusSecret) (dbus.ObjectPath, error) {
	f.createdCollection = collection
	f.createdProps = props
	f.createdSecret = secret
	return dbus.ObjectPath("/org/freedesktop/secrets/collection/login/1"), nil
}
func (f *fakeSecretClient) Close() error { f.closed = true; return nil }

func TestSecretServiceStoreAndLoad(t *testing.T) {
	ctx := context.Background()
	fake := &fakeSecretClient{}
	backend := &secretServiceBackend{
		attrs: map[string]string{"application": "oddward"},
		dial: func(context.Context) (secretServiceClient, error) {
			return fake, nil
		},
	}
	key, found, err := backend.Load(ctx)
	if err != nil || found || key != nil {
		t.Fatalf("empty Load = %x, %v, %v", key, found, err)
	}
	if !fake.closed {
		t.Fatal("secret service connection was not closed")
	}
	want := bytes.Repeat([]byte{0x11}, masterKeySize)
	if err := backend.Store(ctx, want); err != nil {
		t.Fatal(err)
	}
	if fake.createdCollection != "/org/freedesktop/secrets/collection/login" {
		t.Fatalf("created in collection %q", fake.createdCollection)
	}
	if fake.createdSecret.Session != fake.session || fake.createdSecret.ContentType == "" {
		t.Fatalf("created secret = %+v", fake.createdSecret)
	}
	if !bytes.Equal(fake.createdSecret.Value, want) {
		t.Fatalf("stored key = %x, want %x", fake.createdSecret.Value, want)
	}
	if label, _ := fake.createdProps["org.freedesktop.Secret.Item.Label"].Value().(string); label != secretItemLabel {
		t.Fatalf("item label = %q", label)
	}
	if attrs, ok := fake.createdProps["org.freedesktop.Secret.Item.Attributes"].Value().(map[string]string); !ok || attrs["application"] != "oddward" {
		t.Fatalf("item attributes = %#v", fake.createdProps["org.freedesktop.Secret.Item.Attributes"].Value())
	}

	fake.searchUnlocked = []dbus.ObjectPath{dbus.ObjectPath("/org/freedesktop/secrets/collection/login/1")}
	fake.value = append([]byte(nil), want...)
	got, found, err := backend.Load(ctx)
	if err != nil || !found || !bytes.Equal(got, want) {
		t.Fatalf("Load = %x, %v, %v", got, found, err)
	}
	if !fake.gotSecret {
		t.Fatal("GetSecret was not called")
	}
}

func TestSecretServiceUnlockAndUnavailable(t *testing.T) {
	ctx := context.Background()
	want := bytes.Repeat([]byte{0x22}, masterKeySize)
	fake := &fakeSecretClient{
		searchLocked: []dbus.ObjectPath{dbus.ObjectPath("/item")},
		unlocked:     []dbus.ObjectPath{dbus.ObjectPath("/item")},
		value:        want,
	}
	backend := &secretServiceBackend{dial: func(context.Context) (secretServiceClient, error) { return fake, nil }}
	key, found, err := backend.Load(ctx)
	if err != nil || !found || !bytes.Equal(key, want) {
		t.Fatalf("locked Load = %x, %v, %v", key, found, err)
	}
	fake.searchUnlocked = nil
	fake.unlockErr = errors.New("dismissed")
	if _, _, err := backend.Load(ctx); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("unlock failure = %v, want ErrKeyUnavailable", err)
	}
	down := &secretServiceBackend{dial: func(context.Context) (secretServiceClient, error) { return nil, errors.New("no bus") }}
	if _, _, err := down.Load(ctx); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("dial failure = %v, want ErrKeyUnavailable", err)
	}
	if err := down.Store(ctx, want); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatalf("Store dial failure = %v, want ErrKeyUnavailable", err)
	}
}
