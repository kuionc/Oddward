// SPDX-License-Identifier: GPL-3.0-or-later
package gamedl_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gamedl"
	"github.com/nerv-base/Oddward/internal/gameres"
)

func TestBlobStampReusedAcrossRestartAndDetectsTamper(t *testing.T) {
	ctx := context.Background()
	data := bytes.Repeat([]byte("stamped-blob-payload-block-"), 2048) // > 50 KiB (> 8 KiB sample)
	obj := identity(data)
	work, state := t.TempDir(), t.TempDir()
	downloads := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			downloads++
		}
		http.ServeContent(w, r, "fixture", zeroTime, bytes.NewReader(data))
	}))
	defer server.Close()
	db := testDB(t)
	newEngine := func() *gamedl.Engine {
		t.Helper()
		e, err := gamedl.New(gamedl.Options{
			DB: db, WorkRoot: work, StateRoot: state, Client: server.Client(),
			Resolve: func(context.Context, gameres.Source) ([]string, error) { return []string{server.URL}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	e := newEngine()
	task := gamedl.Task{
		ID: "stamp-1", Kind: gamedl.TaskPreloadFiles, ListHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Transfers: []gamedl.Transfer{{Object: obj, Source: gameres.Source{Kind: gameres.SourceCAS, Object: obj}}},
	}
	if err := e.Run(ctx, task, nil); err != nil {
		t.Fatal(err)
	}
	var hashed int64
	stamp, hit, err := e.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n })
	if err != nil || !hit || hashed != 0 || stamp.MD5 != obj.MD5 || stamp.Size != obj.Size {
		t.Fatalf("expected stamp hit after Run: hit=%t hashed=%d stamp=%+v err=%v", hit, hashed, stamp, err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening after restart must reuse persisted cache/stamps.json with zero full MD5.
	e2 := newEngine()
	defer e2.Close()
	hashed = 0
	stamp2, hit2, err := e2.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n })
	if err != nil || !hit2 || hashed != 0 || stamp2 != stamp {
		t.Fatalf("expected persisted stamp hit after restart: hit=%t hashed=%d stamp=%+v err=%v", hit2, hashed, stamp2, err)
	}

	// Same-tick head overwrite of equal size must fail sample check and fall back to full MD5 -> ErrChecksum.
	blobFile := filepath.Join(work, "cache", "blobs", obj.String())
	corrupt := bytes.Clone(data)
	corrupt[0] ^= 0xff
	if err := os.WriteFile(blobFile, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	hashed = 0
	_, hit3, err := e2.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n })
	requireKind(t, err, gamedl.ErrChecksum)
	if hit3 || hashed == 0 {
		t.Fatalf("tampered blob must miss stamp and run full MD5: hit=%t hashed=%d", hit3, hashed)
	}
	// Remaining must also recognize the tampered stamped blob as needing download.
	rem, err := e2.Remaining(ctx, task.Transfers)
	if err != nil || rem != obj.Size {
		t.Fatalf("Remaining on tampered stamped blob = %d err=%v, want %d", rem, err, obj.Size)
	}
	// Re-running must self-heal by re-downloading and recording a fresh stamp.
	task2 := gamedl.Task{
		ID: "stamp-2", Kind: gamedl.TaskPreloadFiles, ListHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Transfers: []gamedl.Transfer{{Object: obj, Source: gameres.Source{Kind: gameres.SourceCAS, Object: obj}}},
	}
	if err := e2.Run(ctx, task2, nil); err != nil {
		t.Fatal(err)
	}
	if downloads < 2 {
		t.Fatalf("expected self-heal re-download, got %d downloads", downloads)
	}
	hashed = 0
	if _, hit, err := e2.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n }); err != nil || !hit || hashed != 0 {
		t.Fatalf("post-heal stamp check: hit=%t hashed=%d err=%v", hit, hashed, err)
	}
}

func TestVerifyBlobFastPopulatesMissingStampFromLegacyBlob(t *testing.T) {
	ctx := context.Background()
	data := bytes.Repeat([]byte("legacy-blob-"), 1024)
	obj := identity(data)
	work, state := t.TempDir(), t.TempDir()
	db := testDB(t)
	if err := os.MkdirAll(filepath.Join(work, "cache", "blobs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "cache", "blobs", obj.String()), data, 0600); err != nil {
		t.Fatal(err)
	}
	newEngine := func() *gamedl.Engine {
		t.Helper()
		e, err := gamedl.New(gamedl.Options{
			DB: db, WorkRoot: work, StateRoot: state, Client: http.DefaultClient,
			Resolve: func(context.Context, gameres.Source) ([]string, error) { return nil, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := newEngine()
	var hashed int64
	if _, hit, err := e.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n }); err != nil || hit || hashed != obj.Size {
		t.Fatalf("unstamped blob must fall back to full MD5 once: hit=%t hashed=%d err=%v", hit, hashed, err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	// Second open hits persisted stamp with zero full MD5.
	e2 := newEngine()
	defer e2.Close()
	hashed = 0
	if _, hit, err := e2.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n }); err != nil || !hit || hashed != 0 {
		t.Fatalf("expected persisted stamp on reopen: hit=%t hashed=%d err=%v", hit, hashed, err)
	}
}

func TestAdoptBlobMovesOrCopiesVerifiedBlobWithStamp(t *testing.T) {
	ctx := context.Background()
	data := bytes.Repeat([]byte("adopt-preload-blob-"), 1024)
	obj := identity(data)
	baseDir := t.TempDir()
	srcWork := filepath.Join(baseDir, "preload")
	dstWork := filepath.Join(baseDir, "main")
	stateDir := t.TempDir()
	for _, dir := range []string{srcWork, dstWork} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "fixture", zeroTime, bytes.NewReader(data))
	}))
	defer server.Close()
	db := testDB(t)
	resolve := func(context.Context, gameres.Source) ([]string, error) { return []string{server.URL}, nil }

	for _, move := range []bool{false, true} {
		t.Run(map[bool]string{false: "copy", true: "move"}[move], func(t *testing.T) {
			sWork := filepath.Join(baseDir, map[bool]string{false: "src-copy", true: "src-move"}[move])
			dWork := filepath.Join(baseDir, map[bool]string{false: "dst-copy", true: "dst-move"}[move])
			for _, dir := range []string{sWork, dWork} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			src, err := gamedl.New(gamedl.Options{DB: db, WorkRoot: sWork, StateRoot: stateDir, Client: server.Client(), Resolve: resolve})
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			task := gamedl.Task{
				ID: "adopt-" + map[bool]string{false: "copy", true: "move"}[move], Kind: gamedl.TaskPreloadFiles,
				ListHash:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Transfers: []gamedl.Transfer{{Object: obj, Source: gameres.Source{Kind: gameres.SourceCAS, Object: obj}}},
			}
			if err := src.Run(ctx, task, nil); err != nil {
				t.Fatal(err)
			}
			dst, err := gamedl.New(gamedl.Options{DB: db, WorkRoot: dWork, StateRoot: stateDir, Client: server.Client(), Resolve: resolve})
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			if err := dst.AdoptBlob(ctx, src, obj, move); err != nil {
				t.Fatalf("AdoptBlob(move=%t): %v", move, err)
			}
			var hashed int64
			if _, hit, err := dst.VerifyBlobFast(ctx, obj, func(n int64) { hashed += n }); err != nil || !hit || hashed != 0 {
				t.Fatalf("adopted blob should hit stamp immediately: hit=%t hashed=%d err=%v", hit, hashed, err)
			}
			_, srcErr := src.BlobPath(obj)
			if move && !errors.Is(srcErr, os.ErrNotExist) {
				t.Fatalf("moved blob still exists in source: err=%v", srcErr)
			}
			if !move && srcErr != nil {
				t.Fatalf("copied blob disappeared from source: err=%v", srcErr)
			}
		})
	}
}
