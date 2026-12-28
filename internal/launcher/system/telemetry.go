// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"net/http"

	"github.com/nerv-base/Oddward/internal/telemetry"
)

func NewReportJournal() *telemetry.Journal {
	return &telemetry.Journal{}
}

type Telemetry struct {
	*telemetry.Client
}

func NewTelemetry(endpoint, version, dir string, transport http.RoundTripper) *Telemetry {
	return &Telemetry{Client: telemetry.New(endpoint, version, dir, transport)}
}
