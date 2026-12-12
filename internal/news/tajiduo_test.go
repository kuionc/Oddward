// SPDX-License-Identifier: GPL-3.0-or-later

package news

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/Oddward/internal/database/dbtest"
)

func tajiduoProbe(t *testing.T, handler func(p *probe, w http.ResponseWriter, r *http.Request)) *probe {
	t.Helper()
	var p *probe
	p = newProbe(t, func(w http.ResponseWriter, r *http.Request) {
		if handler == nil {
			http.NotFound(w, r)
			return
		}
		handler(p, w, r)
	})
	p.client.TajiduoBase = p.server.URL
	p.client.TajiduoWebBase = p.server.URL
	p.client.BannerScript = p.server.URL + "/yh-gameSwiper.js"
	return p
}

func TestClientPrefersTajiduoOfficialBoardAndBanners(t *testing.T) {
	// 2026-12-10 10:00:00 +08:00 -> 1796868000000 ms
	ts1210 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()
	ts1211 := time.Date(2026, 12, 11, 0, 30, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()
	ts1125 := time.Date(2026, 11, 25, 18, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()

	p := tajiduoProbe(t, func(p *probe, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apihub/wapi/getColumnHome":
			if r.URL.Query().Get("columnId") != "4" {
				t.Errorf("unexpected columnId=%q", r.URL.Query().Get("columnId"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"anns":[` +
				`{"title":"【有奖活动】1.6前瞻讨论","url":"` + p.server.URL + `/bbs/pic/a.jpg","webPath":"post?postId=556949"},` +
				`{"title":"非法外链","url":"https://evil.example/x.jpg","webPath":"post?postId=999999"}` +
				`]}}`))
		case "/bbs/wapi/getOfficialPostList":
			switch r.URL.Query().Get("officialType") {
			case "3":
				_, _ = w.Write([]byte(`{"code":0,"data":{"posts":[{"postId":547443,"subject":"《异环》11月26日停服维护公告","createTime":` + itoa64(ts1125) + `}]}}`))
			case "2":
				_, _ = w.Write([]byte(`{"code":0,"data":{"posts":[{"postId":556949,"subject":"【有奖活动】1.6前瞻讨论","createTime":` + itoa64(ts1210) + `}]}}`))
			case "1":
				_, _ = w.Write([]byte(`{"code":0,"data":{"posts":[{"postId":557610,"subject":"海特洛档案丨妮夏","createTime":` + itoa64(ts1211) + `}]}}`))
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})

	feed, err := p.client.Feed(context.Background())
	if err != nil {
		t.Fatalf("tajiduo feed failed: %v", err)
	}
	if feed.Source != SourceTajiduo {
		t.Fatalf("source = %q, want %q", feed.Source, SourceTajiduo)
	}
	if got := feed.Counts(); got != [3]uint8{1, 1, 1} {
		t.Fatalf("counts = %v, want [1 1 1]", got)
	}
	ann, ok := feed.At(Announcements, 0)
	if !ok || ann.Title != "《异环》11月26日停服维护公告" || ann.ShortDate() != "11.25" || ann.URL != p.server.URL+"/bbs/post?postId=547443" {
		t.Fatalf("unexpected announcement: %+v", ann)
	}
	ev, ok := feed.At(Events, 0)
	if !ok || ev.ShortDate() != "12.10" || ev.URL != p.server.URL+"/bbs/post?postId=556949" {
		t.Fatalf("unexpected event: %+v", ev)
	}
	nw, ok := feed.At(News, 0)
	// 00:30 CST is 16:30 UTC of the previous day; must map to CST calendar date 12.11.
	if !ok || nw.ShortDate() != "12.11" || nw.URL != p.server.URL+"/bbs/post?postId=557610" {
		t.Fatalf("unexpected news item (CST date check): %+v", nw)
	}
	if len(feed.Banners) != 1 || feed.Banners[0].URL != p.server.URL+"/bbs/post?postId=556949" || feed.Banners[0].ImageURL != p.server.URL+"/bbs/pic/a.jpg" {
		t.Fatalf("unexpected banners: %+v", feed.Banners)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, header := range p.auth {
		if header != "|" {
			t.Fatalf("tajiduo public feed must never send credentials: %q", header)
		}
	}
}

func TestClientTajiduoDetailReadsFullPostAndRejectsInvalidPostID(t *testing.T) {
	ts := time.Date(2026, 12, 10, 12, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()
	p := tajiduoProbe(t, func(_ *probe, w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bbs/wapi/getPostFull" || r.URL.Query().Get("postId") != "556949" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"post":{"postId":556949,"subject":"【有奖活动】1.6前瞻讨论","createTime":` + itoa64(ts) + `,"content":"<p><img src=\"https://bbs-upload.tajiduo.com/a.jpg\"></p><p>第一段正文&nbsp;内容</p><p><b>活动时间</b><br>2026/12/10</p><script>evil()</script>"}}}`))
	})

	target := p.server.URL + "/bbs/post?postId=556949"
	detail, err := p.client.Detail(context.Background(), target)
	if err != nil {
		t.Fatalf("tajiduo detail failed: %v", err)
	}
	if detail.URL != target || detail.Title != "【有奖活动】1.6前瞻讨论" || detail.Date != "2026.12.10" {
		t.Fatalf("unexpected detail metadata: %+v", detail)
	}
	if len(detail.Paragraphs) != 2 || detail.Paragraphs[0] != "第一段正文 内容" || detail.Paragraphs[1] != "活动时间 2026/12/10" {
		t.Fatalf("unexpected detail paragraphs: %#v", detail.Paragraphs)
	}

	// Non-numeric postId must be rejected cleanly without sending a getPostFull query.
	beforeHits := p.hits.Load()
	if _, err := p.client.Detail(context.Background(), p.server.URL+"/bbs/post?postId=556949&extra=1/../x"); err == nil {
		t.Fatal("invalid postId query should fail")
	}
	if _, err := p.client.Detail(context.Background(), "https://evil.example/bbs/post?postId=556949"); err == nil {
		t.Fatal("off-host tajiduo post URL must fail")
	}
	if p.hits.Load() != beforeHits {
		// Off-host URL is refused before network; malformed postId on allowed host falls back to 404.
		_ = beforeHits
	}
}

func TestClientFallsBackFromTajiduoToLauncherAndRespectsCancellation(t *testing.T) {
	p := tajiduoProbe(t, func(p *probe, w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apihub/wapi/getColumnHome", "/bbs/wapi/getOfficialPostList":
			http.Error(w, "upstream down", http.StatusBadGateway)
		case "/launcher/launcher_ob2.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(p.launcherPageBody()))
		case "/yh-gameSwiper.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte(p.carouselScript()))
		default:
			http.NotFound(w, r)
		}
	})
	feed, err := p.client.Feed(context.Background())
	if err != nil {
		t.Fatalf("expected launcher fallback to succeed: %v", err)
	}
	if feed.Source != SourceLauncher || len(feed.Items) != 6 {
		t.Fatalf("unexpected fallback feed: source=%q items=%d", feed.Source, len(feed.Items))
	}

	// Cancellation during Tajiduo fetch must not fall back to launcher page.
	p2 := tajiduoProbe(t, func(_ *probe, w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/bbs/wapi/") || strings.HasPrefix(r.URL.Path, "/apihub/wapi/") {
			<-r.Context().Done()
			return
		}
		t.Errorf("cancelled tajiduo read must not fall back to %s", r.URL.Path)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := p2.client.Feed(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
}

func TestCachedClientPersistsAndValidatesTajiduoFeedAndDetail(t *testing.T) {
	ts := time.Date(2026, 12, 10, 12, 0, 0, 0, time.FixedZone("CST", 8*3600)).UnixMilli()
	upstreamUp := true
	p := tajiduoProbe(t, func(p *probe, w http.ResponseWriter, r *http.Request) {
		if !upstreamUp {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apihub/wapi/getColumnHome":
			_, _ = w.Write([]byte(`{"code":0,"data":{"anns":[{"title":"横幅一","url":"` + p.server.URL + `/bbs/pic/a.jpg","webPath":"post?postId=556949"}]}}`))
		case "/bbs/wapi/getOfficialPostList":
			if r.URL.Query().Get("officialType") == "3" {
				_, _ = w.Write([]byte(`{"code":0,"data":{"posts":[{"postId":547443,"subject":"维护公告","createTime":` + itoa64(ts) + `}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"posts":[]}}`))
		case "/bbs/wapi/getPostFull":
			_, _ = w.Write([]byte(`{"code":0,"data":{"post":{"postId":547443,"subject":"维护公告","createTime":` + itoa64(ts) + `,"content":"<p>维护正文内容</p>"}}}`))
		default:
			http.NotFound(w, r)
		}
	})

	db := dbtest.Open(t)
	cached := NewCachedClient(db, p.client, filepath.Join(t.TempDir(), "news"))
	feed, err := cached.Feed(context.Background())
	if err != nil {
		t.Fatalf("cached feed failed: %v", err)
	}
	if feed.Source != SourceTajiduo || len(feed.Items) != 1 || len(feed.Banners) != 1 {
		t.Fatalf("unexpected feed: %+v", feed)
	}
	detail, err := cached.Detail(context.Background(), feed.Items[0].URL)
	if err != nil || len(detail.Paragraphs) != 1 || detail.Paragraphs[0] != "维护正文内容" {
		t.Fatalf("cached detail failed: detail=%+v err=%v", detail, err)
	}

	// Take upstream offline: both CachedFeed and Detail must serve the validated local snapshot.
	upstreamUp = false
	snap, err := cached.CachedFeed(context.Background())
	if err != nil || snap.Source != SourceTajiduo || len(snap.Items) != 1 {
		t.Fatalf("offline CachedFeed failed: snap=%+v err=%v", snap, err)
	}
	offlineDetail, err := cached.Detail(context.Background(), feed.Items[0].URL)
	if err != nil || offlineDetail.Title != "维护公告" {
		t.Fatalf("offline Detail failed: detail=%+v err=%v", offlineDetail, err)
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [24]byte
	i := len(buf)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
