// SPDX-License-Identifier: GPL-3.0-or-later

// Package telemetry 提供自愿活跃统计和独立的手动报告。
package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const timeout = 5 * time.Second

var (
	identifierPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	versionPattern    = regexp.MustCompile(`^(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
	errUnavailable    = errors.New("统计服务不可用")
	errRejected       = errors.New("统计服务未确认接收")
)

type Client struct {
	endpoint string
	version  string
	dir      string
	http     *http.Client
	now      func() time.Time

	mu     sync.Mutex
	active map[string]*activeRequest
}

func New(endpoint, version, dir string, transport http.RoundTripper) *Client {
	c := &Client{dir: dir, version: version, now: time.Now, active: make(map[string]*activeRequest)}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(endpoint, "?#") || len(version) > 64 || !versionPattern.MatchString(version) {
		return c
	}
	c.endpoint = strings.TrimRight(u.String(), "/")
	c.http = &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return c
}

func (c *Client) Available() bool { return c != nil && c.http != nil }

// Report 只提交调用方预览确认的固定字段，重试时沿用同一编号。
func (c *Client) Report(ctx context.Context, code, id string) (string, error) {
	return c.ReportDetails(ctx, code, id, "", "", "")
}

// ReportDetails 仅提交用户确认的内容。空字段省略以兼容原有报告。
func (c *Client) ReportDetails(ctx context.Context, code, id, message, details, attachment string) (string, error) {
	if !c.ValidReport(message, details) || !validLog(attachment) || (attachment != "" && details == "") {
		return "", errRejected
	}
	switch code {
	case "DOWNLOAD_INTERRUPTED", "SERVICE_MAINTENANCE", "RESOURCE_INVALID", "UI_ERROR", "LAUNCH_FAILED":
	default:
		return "", errors.New("无效的问题类型")
	}
	if !identifierPattern.MatchString(id) {
		return "", errors.New("无效的报告编号")
	}
	if !c.Available() {
		return "", errUnavailable
	}
	fields := map[string]string{"report_id": id, "version": c.version, "code": code}
	if message != "" {
		fields["description"] = message
	}
	if details != "" {
		fields["diagnostics"] = details
	}
	if attachment != "" {
		fields["log"] = attachment
	}
	return c.post(ctx, "/v1/reports", fields)
}

func (c *Client) post(ctx context.Context, path string, fields map[string]string) (string, error) {
	body, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	if path == "/v1/reports" && len(body) > 32768 {
		return "", errRejected
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+path, bytes.NewReader(body))
	if err != nil {
		return "", errUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errRejected
	}
	const maxReply = 1024
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
	if err != nil || len(data) > maxReply {
		return "", errRejected
	}
	var receipt struct {
		Accepted bool   `json:"accepted"`
		ReportID string `json:"report_id"`
	}
	if json.Unmarshal(data, &receipt) != nil || !receipt.Accepted || receipt.ReportID != fields["report_id"] {
		return "", errRejected
	}
	return receipt.ReportID, nil
}
