// SPDX-License-Identifier: GPL-3.0-or-later
package telemetry

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCloudReportFields(t *testing.T) {
	const diag = "win=22631;arch=amd64;events=D2.M3"
	const description = "Gallery freezes on zoom"
	calls := 0
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Fatal(err)
		}
		if fields["description"] != description || fields["diagnostics"] != diag || fields["log"] != "T-000s D2.M3" || len(fields) != 6 {
			t.Fatal("预览与发送的字段不同")
		}
		return response(`{"accepted":true,"report_id":"` + reportID + `"}`), nil
	})
	c := New("https://example.org", "1.2.3", t.TempDir(), transport)
	if _, err := c.ReportDetails(t.Context(), "UI_ERROR", reportID, description, diag, "T-000s D2.M3"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"12345678910", ""}, {"a@b.test", ""}, {strings.Repeat("字", 501), ""}, {"", "file=private"}} {
		if _, err := c.ReportDetails(t.Context(), "UI_ERROR", reportID, bad[0], bad[1], ""); err == nil {
			t.Fatal("拒绝传输敏感或格式无效的字段")
		}
	}
	if _, err := c.ReportDetails(t.Context(), "UI_ERROR", reportID, description, diag, "T-000s UID 1234567"); err == nil {
		t.Fatal("原始内容不能发送")
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
