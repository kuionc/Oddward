// SPDX-License-Identifier: GPL-3.0-or-later

package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const reportID = "1234567890abcdef1234567890abcdef"

func TestActiveUTCAndRevocation(t *testing.T) {
	messages := make(chan map[string]string, 10)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.String() != "/v1/active" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request %v %v", r.Method, r.URL)
		}
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Error(err)
		}
		messages <- fields
		io.WriteString(w, `{"accepted":true}`)
	}))
	defer server.Close()
	dir := t.TempDir()
	now := time.Date(2027, 1, 1, 7, 59, 0, 0, time.FixedZone("HKT", 8*3600))
	active := func() *Client {
		c := New(server.URL+"/", "0.5.1-beta.1", dir, server.Client().Transport)
		c.now = func() time.Time { return now }
		if err := c.Active(t.Context()); err != nil {
			t.Fatal(err)
		}
		return c
	}
	check := func(day string) string {
		t.Helper()
		select {
		case fields := <-messages:
			id := fields["monthly_id"]
			if !regexp.MustCompile("^[0-9a-f]{32}$").MatchString(id) || !reflect.DeepEqual(fields, map[string]string{"monthly_id": id, "day": day, "version": "0.5.1-beta.1"}) {
				t.Fatalf("fields %v", fields)
			}
			return id
		default:
			t.Fatal("missing active")
		}
		return ""
	}
	active()
	first := check("2026-12-31")
	active()
	if len(messages) != 0 {
		t.Fatal("duplicate after restart")
	}
	now = now.Add(time.Minute)
	active()
	second := check("2027-01-01")
	if first == second {
		t.Fatal("month reused")
	}
	now = now.Add(24 * time.Hour)
	c := active()
	if check("2027-01-02") != second {
		t.Fatal("month split")
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	active()
	if check("2027-01-02") == second {
		t.Fatal("revoked ID reused")
	}
}

func TestReportConfirmation(t *testing.T) {
	var reply string
	var calls int
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("missing timeout")
		}
		if r.Method != "POST" || r.URL.String() != "https://example.org/v1/reports" || !reflect.DeepEqual(fields, map[string]string{"code": "UI_ERROR", "version": "1.2.3", "report_id": reportID}) {
			t.Fatal(fields)
		}
		return response(reply), nil
	})
	dir := t.TempDir()
	c := New("https://example.org", "1.2.3", dir, transport)
	for _, args := range [][2]string{{"UI_ERROR", strings.ToUpper(reportID)}, {"raw text", reportID}} {
		if _, err := c.Report(t.Context(), args[0], args[1]); err == nil {
			t.Fatal("invalid report")
		}
	}
	if calls != 0 {
		t.Fatal("invalid report sent")
	}
	good := `{"accepted":true,"report_id":"` + reportID + `"}`
	for _, reply = range []string{`{"accepted":true}`, strings.Replace(good, "true", "false", 1), strings.Replace(good, reportID, strings.Repeat("0", 32), 1), good + "{}", good + strings.Repeat(" ", 8192)} {
		if id, err := c.Report(t.Context(), "UI_ERROR", reportID); err == nil || id != "" {
			t.Fatalf("invalid receipt %q", id)
		}
	}
	reply = good
	if id, err := c.Report(t.Context(), "UI_ERROR", reportID); err != nil || id != reportID {
		t.Fatal(id, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatal(files, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestEndpointAndRedirect(t *testing.T) {
	dir := t.TempDir()
	for _, endpoint := range []string{"", "http://example.org", "https://", "https://user@example.org", "https://example.org/?secret", "https://example.org/#a"} {
		if New(endpoint, "1.2.3", dir, nil).Available() {
			t.Error(endpoint)
		}
	}
	for _, version := range []string{"", "01.2.3", "v1.2.3", "1.2.3+private"} {
		if New("https://example.org", version, dir, nil).Available() {
			t.Error(version)
		}
	}
	calls := 0
	c := New("https://example.org", "1.2.3", dir, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		res := response(`{"accepted":true}`)
		res.StatusCode = 307
		res.Header.Set("Location", "https://other.example.org/")
		return res, nil
	}))
	if err := c.Active(t.Context()); err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestActiveClearCancels(t *testing.T) {
	started := make(chan struct{})
	dir := t.TempDir()
	c := New("https://example.org", "1.2.3", dir, roundTrip(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	result := make(chan error, 1)
	go func() { result <- c.Active(t.Context()) }()
	select {
	case <-started:
	case err := <-result:
		t.Fatal("missing request", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if info, err := f.Info(); err != nil || info.Size() > 0 {
			t.Fatal(f, err)
		}
	}
}

func TestConcurrentClientsRetryAfterRejection(t *testing.T) {
	var calls atomic.Int32
	var first string
	dir := t.TempDir()
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Error(err)
		}
		if calls.Add(1) == 1 {
			first = fields["monthly_id"]
			return response(`{"accepted":false}`), nil
		}
		if fields["monthly_id"] != first {
			t.Error("retry changed ID")
		}
		return response(`{"accepted":true}`), nil
	})
	client := func() *Client { return New("https://example.org", "1.2.3", dir, transport) }
	if err := client().Active(t.Context()); err == nil {
		t.Fatal("accepted false")
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := client().Active(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestMonthBoundaryDuringRequest(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC).Unix())
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	c := New("https://example.org", "1.2.3", t.TempDir(), roundTrip(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return response(`{"accepted":true}`), nil
	}))
	var once sync.Once
	c.now = func() time.Time {
		now := time.Unix(clock.Load(), 0).UTC()
		// 等新月请求读取日期后，才允许旧请求完成。
		if now.Year() == 2027 {
			once.Do(func() { close(release) })
		}
		return now
	}
	done := make(chan error, 1)
	go func() { done <- c.Active(t.Context()) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	clock.Add(1)

	if err := c.Active(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("new UTC day lost", calls.Load())
	}
}
