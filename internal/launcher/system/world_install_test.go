// SPDX-License-Identifier: GPL-3.0-or-later
package system

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
	"github.com/nerv-base/Oddward/internal/gameinstall"
)

type worldTestTransport func(*http.Request) (*http.Response, error)

func (f worldTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type worldSlowBody struct {
	io.ReadCloser
	started bool
}

func (b *worldSlowBody) Read(p []byte) (int, error) {
	if !b.started {
		b.started = true
		time.Sleep(300 * time.Millisecond)
		p = p[:min(len(p), 3)]
	}
	return b.ReadCloser.Read(p)
}

func worldTestArchive(t *testing.T, xml []byte) []byte {
	t.Helper()
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	if _, err := z.Write(xml); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	padding := aes.BlockSize - compressed.Len()%aes.BlockSize
	body := append(compressed.Bytes(), bytes.Repeat([]byte{byte(padding)}, padding)...)
	block, err := aes.NewCipher([]byte("3000001@Patcher0"))
	if err != nil {
		t.Fatal(err)
	}
	cipher.NewCBCEncrypter(block, []byte("PatcherSDK000000")).CryptBlocks(body, body)
	raw := append([]byte("PatcherXML0\x00"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(raw[len(raw)-4:], uint32(len(xml)))
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	entry, err := w.Create("ResList.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(append(raw, body...)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func TestWorldInstallPlansAndResumesAnIndependentResourceTree(t *testing.T) {
	ctx := context.Background()
	reused, container, extracted := []byte("local"), []byte("xworldy"), []byte("world")
	xml := []byte(fmt.Sprintf("<ResList version=\"1.5.0\" tag=\"baseTag\">"+
		"<Res filename=\"HT/local.pak\" md5=\"%x\" filesize=\"5\"/>"+
		"<Res filename=\"HT/local-copy.pak\" md5=\"%x\" filesize=\"5\"/>"+
		"<Package><Pak md5=\"%x\" filesize=\"7\"><Entry name=\"HT/global.pak\" md5=\"%x\" size=\"5\" offset=\"1\"/></Pak></Package>"+
		"</ResList>", md5.Sum(reused), md5.Sum(reused), md5.Sum(container), md5.Sum(extracted)))
	archive := worldTestArchive(t, xml)
	changedXML := bytes.Replace(xml, []byte("</ResList>"), []byte("<!--hotfix--></ResList>"), 1)
	changedArchive := worldTestArchive(t, changedXML)
	var manifestChanged atomic.Bool
	var downloads atomic.Int32
	client := &http.Client{Transport: worldTestTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		var wholeDownload bool
		switch r.URL.Path {
		case "/clientRes/PC_150/Version/Windows/config.xml":
			manifest := xml
			if manifestChanged.Load() {
				manifest = changedXML
			}
			fmt.Fprintf(w, "<config><ResVersion>1.5.0</ResVersion><PreReleaseBranch>PC_160</PreReleaseBranch><PreReleaseVersion>1.6.0</PreReleaseVersion><Extra><listHash>%x</listHash></Extra></config>", md5.Sum(manifest))
		case "/clientRes/PC_150/Version/Windows/version/1.5.0/ResList.bin.zip":
			if manifestChanged.Load() {
				_, _ = w.Write(changedArchive)
			} else {
				_, _ = w.Write(archive)
			}
		default:
			hash := fmt.Sprintf("%x", md5.Sum(container))
			if r.URL.Host != "ntecdn1.perfectworld.com" && r.URL.Host != "ntecdn2.perfectworld.com" || r.URL.Path != "/clientRes/PC_150/Res/"+hash[:1]+"/"+hash+".7" {
				t.Errorf("意外的地址 %s", r.URL)
				http.NotFound(w, r)
				break
			}
			if r.Method == http.MethodGet && r.Header.Get("Range") == "" {
				downloads.Add(1)
				wholeDownload = true
			}
			w.Header().Set("Content-Length", "7")
			if r.Method == http.MethodGet {
				_, _ = w.Write(container)
			}
		}
		resp := w.Result()
		resp.Request = r
		if wholeDownload {
			resp.Body = &worldSlowBody{ReadCloser: resp.Body}
		}
		return resp, nil
	})}
	b := &GameDownloadBackend{DB: dbtest.Open(t), StateRoot: t.TempDir(), Client: client}
	source, target := t.TempDir(), t.TempDir()
	local := filepath.Join(source, "Client", "WindowsNoEditor", "HT", "local.pak")
	if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, reused, 0600); err != nil {
		t.Fatal(err)
	}
	reuse, network, err := b.WorldInstall(ctx, source, target, false, nil)
	if err != nil || reuse != 5 || network != 7 || downloads.Load() != 0 {
		t.Fatalf("规划复用 %d，下载 %d，请求 %d，错误 %v", reuse, network, downloads.Load(), err)
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("规划修改了目标 %v %v", entries, err)
	}
	if _, _, err := b.WorldInstall(ctx, source, source, true, nil); !errors.Is(err, gameinstall.ErrUnsafeTarget) {
		t.Fatalf("重叠目录校验 %v", err)
	}
	other := t.TempDir()
	if _, _, err := b.WorldInstall(ctx, source, other, true, nil); err == nil {
		t.Fatal("未预览的目标被接受")
	}
	if err := os.WriteFile(local, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.WorldInstall(ctx, source, target, true, nil); !errors.Is(err, errWorldPreview) || downloads.Load() != 0 {
		t.Fatalf("下载需求增加后仍执行，下载 %d，错误 %v", downloads.Load(), err)
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("拒绝执行时修改了目标 %v %v", entries, err)
	}
	if err := os.WriteFile(local, reused, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.WorldInstall(ctx, source, target, false, nil); err != nil {
		t.Fatal(err)
	}
	manifestChanged.Store(true)
	if _, _, err := b.WorldInstall(ctx, source, target, true, nil); !errors.Is(err, errWorldPreview) || downloads.Load() != 0 {
		t.Fatalf("同版本清单变化后仍执行，下载 %d，错误 %v", downloads.Load(), err)
	}
	if _, _, err := b.WorldInstall(ctx, source, target, false, nil); err != nil {
		t.Fatal(err)
	}
	stop, cancel := context.WithCancel(ctx)
	defer cancel()
	var sawLiveDownload bool
	var lastDone int64
	_, _, err = b.WorldInstall(stop, source, target, true, func(done, total int64) {
		if total != 22 || done < lastDone || done > total {
			t.Errorf("进度 %d/%d", done, total)
		}
		lastDone = done
		if done > 0 && done < 7 {
			sawLiveDownload = true
		}
		if done > 7 {
			cancel()
		}
	})
	if !sawLiveDownload {
		t.Error("整 Pak 下载结束前没有收到字节进度")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("中断错误 %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "Client")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("中断时已发布 Client，错误 %v", err)
	}
	// 剩余空间足够完整暂存，已下载的对象不应重复预留。
	b.free = func(string) (int64, error) { return (64 << 20) + 15, nil }
	var published bool
	_, _, err = b.WorldInstall(ctx, source, target, true, func(done, total int64) {
		if done == total {
			_, err := os.Stat(filepath.Join(target, "Client"))
			published = err == nil
		}
	})
	if err != nil || downloads.Load() != 1 || !published {
		t.Fatalf("重试下载 %d，已发布 %t，错误 %v", downloads.Load(), published, err)
	}
	for name, want := range map[string][]byte{"local.pak": reused, "local-copy.pak": reused, "global.pak": extracted} {
		path := filepath.Join(target, "Client", "WindowsNoEditor", "HT", name)
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s 内容 %q，错误 %v", name, got, err)
		}
		if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(local); err != nil || !bytes.Equal(got, reused) {
		t.Fatalf("国服文件被修改 %q %v", got, err)
	}
}
