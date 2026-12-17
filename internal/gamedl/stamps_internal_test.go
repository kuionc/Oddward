// SPDX-License-Identifier: GPL-3.0-or-later
package gamedl

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func testObject(data []byte) gameres.Object {
	sum := md5.Sum(data)
	return gameres.Object{MD5: hex.EncodeToString(sum[:]), Size: int64(len(data))}
}

// If a larger later-index blob hits a fatal error during parallel full-MD5
// fallback and triggers internal cancellation, skipped earlier entries must not
// cause Engine.Run to return nil or Remaining to return (0, nil).
func TestConcurrentVerifyInternalCancelPropagatesFatalError(t *testing.T) {
	ctx := context.Background()
	work, state := t.TempDir(), t.TempDir()
	blobsDir := filepath.Join(work, "cache", "blobs")
	if err := os.MkdirAll(blobsDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Create unstamped blobs: indices 0..7 are smaller, index 8 is largest so LPT
	// schedules index 8 first and triggers internal cancellation before smaller ones finish.
	transfers := make([]Transfer, 0, 9)
	for i := range 8 {
		payload := bytes.Repeat([]byte{byte('a' + i)}, 16<<10+i*17)
		obj := testObject(payload)
		if err := os.WriteFile(filepath.Join(blobsDir, obj.String()), payload, 0600); err != nil {
			t.Fatal(err)
		}
		transfers = append(transfers, Transfer{Object: obj, Source: gameres.Source{Kind: gameres.SourceCAS, Object: obj}})
	}
	fatalPayload := bytes.Repeat([]byte("FATAL-LARGE-BLOB-"), 8192)
	fatalObj := testObject(fatalPayload)
	if err := os.WriteFile(filepath.Join(blobsDir, fatalObj.String()), fatalPayload, 0600); err != nil {
		t.Fatal(err)
	}
	transfers = append(transfers, Transfer{Object: fatalObj, Source: gameres.Source{Kind: gameres.SourceCAS, Object: fatalObj}})

	e, err := New(Options{
		DB: dbtest.Open(t), WorkRoot: work, StateRoot: state, Client: http.DefaultClient,
		Resolve: func(context.Context, gameres.Source) ([]string, error) { return nil, errors.New("unexpected network") },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	injected := failure(ErrPermission, "injected fatal read", fatalObj.String(), errors.New("access denied"))
	prevHook := blobVerifyTestHook
	blobVerifyTestHook = func(obj gameres.Object) error {
		if obj == fatalObj {
			return injected
		}
		return nil
	}
	defer func() { blobVerifyTestHook = prevHook }()

	if rem, err := e.Remaining(ctx, transfers); err == nil {
		t.Fatalf("Remaining 吞掉了并发校验中的致命错误: rem=%d err=nil", rem)
	} else {
		var te *TaskError
		if !errors.As(err, &te) || te.Kind != ErrPermission {
			t.Fatalf("Remaining 返回了非预期错误: %v", err)
		}
	}

	task := Task{
		ID:        "fatal-cancel-1",
		Kind:      TaskPreloadFiles,
		ListHash:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Transfers: transfers,
	}
	if err := e.Run(ctx, task, nil); err == nil {
		t.Fatal("Engine.Run 吞掉了并发校验中的致命错误并返回 nil")
	} else {
		var te *TaskError
		if !errors.As(err, &te) || te.Kind != ErrPermission {
			t.Fatalf("Engine.Run 返回了非预期错误: %v", err)
		}
	}
}
