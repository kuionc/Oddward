// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nerv-base/Oddward/internal/cnlogin/accounts"
	"github.com/nerv-base/Oddward/internal/database"
)

const linuxAccountPreferenceVersion = 1

type linuxAccountPreference struct {
	Version int                     `json:"version"`
	Backend accounts.AccountBackend `json:"backend"`
}

// loadLinuxAccountPreference reads the non-secret account key backend choice.
// A missing file means the default auto selection. A damaged file is reported
// without being removed, and the caller keeps using auto.
func loadLinuxAccountPreference(path string) (accounts.AccountBackend, error) {
	if !filepath.IsAbs(path) {
		return accounts.BackendAuto, errors.New("account preference path must be absolute")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return accounts.BackendAuto, nil
	}
	if err != nil {
		return accounts.BackendAuto, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return accounts.BackendAuto, errors.New("account preference must be a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return accounts.BackendAuto, err
	}
	if len(data) > 4096 {
		return accounts.BackendAuto, errors.New("account preference is too large")
	}
	var doc linuxAccountPreference
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&doc); err != nil {
		return accounts.BackendAuto, fmt.Errorf("read account preference: %w", err)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return accounts.BackendAuto, errors.New("read account preference: trailing document")
	}
	if doc.Version != linuxAccountPreferenceVersion {
		return accounts.BackendAuto, fmt.Errorf("unsupported account preference version %d", doc.Version)
	}
	if strings.TrimSpace(string(doc.Backend)) == "" {
		return accounts.BackendAuto, errors.New("account preference backend is empty")
	}
	choice, err := accounts.ParseAccountBackend(string(doc.Backend))
	if err != nil {
		return accounts.BackendAuto, err
	}
	return choice, nil
}

// saveLinuxAccountPreference atomically writes the non-secret preference. A
// future settings UI can call this; the backend still takes effect at startup.
func saveLinuxAccountPreference(path string, backend accounts.AccountBackend) error {
	if !filepath.IsAbs(path) {
		return errors.New("account preference path must be absolute")
	}
	choice, err := accounts.ParseAccountBackend(string(backend))
	if err != nil {
		return err
	}
	data, err := json.Marshal(linuxAccountPreference{
		Version: linuxAccountPreferenceVersion,
		Backend: choice,
	})
	if err != nil {
		return err
	}
	return database.WriteMirror(path, data)
}

// resolveLinuxAccountBackend applies the documented precedence: explicit CLI
// flag, then environment override, then the stored GUI preference, then auto.
func resolveLinuxAccountBackend(flagValue, envValue string, stored accounts.AccountBackend) (accounts.AccountBackend, error) {
	if value := strings.TrimSpace(flagValue); value != "" {
		return accounts.ParseAccountBackend(value)
	}
	if value := strings.TrimSpace(envValue); value != "" {
		return accounts.ParseAccountBackend(value)
	}
	if stored == "" {
		return accounts.BackendAuto, nil
	}
	return accounts.ParseAccountBackend(string(stored))
}
