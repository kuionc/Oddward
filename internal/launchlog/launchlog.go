// SPDX-License-Identifier: GPL-3.0-or-later

// Package launchlog writes bounded, rotated, credential-free diagnostic logs
// for Oddward under its private launcher logs directory.
package launchlog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMaxFileBytes  int64 = 2 << 20  // 2 MiB per log file
	DefaultMaxTotalBytes int64 = 10 << 20 // 10 MiB total across retained files
	DefaultMaxFiles      int   = 7

	filePrefix   = "oddward-"
	fileSuffix   = ".log"
	maxLineBytes = 4096
)

// Options configures a rotated launcher log writer.
type Options struct {
	Dir           string
	MaxFileBytes  int64
	MaxTotalBytes int64
	MaxFiles      int
	Mirror        io.Writer // optional secondary sink (for example os.Stderr)
	Now           func() time.Time
}

// Writer serializes log writes, rotates by day and size, prunes old files,
// sanitizes sensitive tokens/query strings, and supports safe in-process Clear.
type Writer struct {
	dir           string
	maxFileBytes  int64
	maxTotalBytes int64
	maxFiles      int
	mirror        io.Writer
	now           func() time.Time

	mu     sync.Mutex
	file   *os.File
	path   string
	day    string
	size   int64
	closed bool
}

// Open validates opts.Dir and prepares a rotated log writer.
func Open(opts Options) (*Writer, error) {
	if opts.Dir == "" || !filepath.IsAbs(opts.Dir) {
		return nil, errors.New("launchlog: directory must be absolute")
	}
	dir := filepath.Clean(opts.Dir)
	if filepath.Dir(dir) == dir {
		return nil, errors.New("launchlog: directory cannot be a volume root")
	}
	if err := ensureSafeDir(dir); err != nil {
		return nil, err
	}
	maxFile := opts.MaxFileBytes
	if maxFile <= 0 {
		maxFile = DefaultMaxFileBytes
	}
	maxTotal := opts.MaxTotalBytes
	if maxTotal <= 0 {
		maxTotal = DefaultMaxTotalBytes
	}
	if maxTotal < maxFile {
		maxTotal = maxFile
	}
	maxFiles := opts.MaxFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxFiles
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	w := &Writer{
		dir:           dir,
		maxFileBytes:  maxFile,
		maxTotalBytes: maxTotal,
		maxFiles:      maxFiles,
		mirror:        opts.Mirror,
		now:           nowFn,
	}
	w.pruneLocked(0)
	return w, nil
}

// Dir returns the validated logs directory path.
func (w *Writer) Dir() string {
	if w == nil {
		return ""
	}
	return w.dir
}

// Write sanitizes p, mirrors it to the optional secondary sink, and appends it
// to the active rotated log file.
func (w *Writer) Write(p []byte) (int, error) {
	if w == nil {
		return len(p), nil
	}
	clean := sanitizeLogBytes(p)
	if w.mirror != nil {
		_, _ = w.mirror.Write(clean)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return len(p), nil
	}
	day := w.now().In(time.Local).Format("2006-01-02")
	if w.file != nil && w.day != day {
		w.closeFileLocked()
	}
	if w.file != nil && w.size > 0 && w.size+int64(len(clean)) > w.maxFileBytes {
		w.rotateActiveLocked()
	}
	if w.file == nil {
		if err := w.openDayLocked(day, int64(len(clean))); err != nil {
			return len(p), err
		}
	}
	n, err := w.file.Write(clean)
	w.size += int64(n)
	if err != nil {
		return len(p), err
	}
	return len(p), nil
}

// Clear closes the active handle, deletes managed .log files in the log
// directory without following symlinks, and reopens lazily on the next write.
func (w *Writer) Clear(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closeFileLocked()
	if err := verifyExistingSafeDir(w.dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), fileSuffix) {
			continue
		}
		full := filepath.Join(w.dir, entry.Name())
		fi, err := os.Lstat(full)
		if err != nil {
			continue
		}
		if isReparse(fi) || !fi.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Close flushes and closes any open log file handle.
func (w *Writer) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	return w.closeFileLocked()
}

func (w *Writer) closeFileLocked() error {
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	w.path = ""
	w.day = ""
	w.size = 0
	return err
}

func (w *Writer) openDayLocked(day string, incoming int64) error {
	if err := ensureSafeDir(w.dir); err != nil {
		return err
	}
	target := filepath.Join(w.dir, filePrefix+day+fileSuffix)
	if fi, err := os.Lstat(target); err == nil {
		if isReparse(fi) || !fi.Mode().IsRegular() {
			return errors.New("launchlog: refusing non-regular log target")
		}
		if fi.Size() > 0 && fi.Size()+incoming > w.maxFileBytes {
			w.day = day
			w.path = target
			w.rotateActiveLocked()
		}
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return errors.New("launchlog: opened non-regular log file")
	}
	w.file = f
	w.path = target
	w.day = day
	w.size = fi.Size()
	w.pruneLocked(incoming)
	return nil
}

func (w *Writer) rotateActiveLocked() {
	day := w.day
	oldPath := w.path
	_ = w.closeFileLocked()
	if day == "" || oldPath == "" {
		return
	}
	nextIdx := nextRotationIndex(w.dir, day)
	rotated := filepath.Join(w.dir, fmt.Sprintf("%s%s.%03d%s", filePrefix, day, nextIdx, fileSuffix))
	_ = os.Rename(oldPath, rotated)
	w.pruneLocked(0)
}

func nextRotationIndex(dir, day string) int {
	prefix := filePrefix + day + "."
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 1
	}
	best := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, prefix), fileSuffix)
		if n, err := strconv.Atoi(mid); err == nil && n > best {
			best = n
		}
	}
	return best + 1
}

type logCandidate struct {
	path    string
	name    string
	size    int64
	modTime time.Time
	active  bool
}

func (w *Writer) pruneLocked(incoming int64) {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	var files []logCandidate
	var totalBytes int64
	if incoming > 0 {
		totalBytes += incoming
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), fileSuffix) {
			continue
		}
		full := filepath.Join(w.dir, entry.Name())
		fi, err := os.Lstat(full)
		if err != nil || isReparse(fi) || !fi.Mode().IsRegular() {
			continue
		}
		active := w.path != "" && strings.EqualFold(filepath.Clean(full), filepath.Clean(w.path))
		files = append(files, logCandidate{
			path:    full,
			name:    entry.Name(),
			size:    fi.Size(),
			modTime: fi.ModTime(),
			active:  active,
		})
		totalBytes += fi.Size()
	}
	if len(files) <= w.maxFiles && totalBytes <= w.maxTotalBytes {
		return
	}
	// Oldest files first; keep active file last so it is never deleted while open.
	sort.Slice(files, func(i, j int) bool {
		if files[i].active != files[j].active {
			return !files[i].active
		}
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.Before(files[j].modTime)
		}
		return files[i].name < files[j].name
	})
	remaining := len(files)
	for _, f := range files {
		if f.active {
			continue
		}
		if remaining <= w.maxFiles && totalBytes <= w.maxTotalBytes {
			break
		}
		if err := os.Remove(f.path); err == nil || errors.Is(err, os.ErrNotExist) {
			remaining--
			totalBytes -= f.size
		}
	}
}

func verifyExistingSafeDir(dir string) error {
	for cur := filepath.Clean(dir); ; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if !fi.IsDir() || isReparse(fi) {
			return errors.New("launchlog: refusing symlink or non-directory path")
		}
		if filepath.Dir(cur) == cur {
			return nil
		}
	}
}

func ensureSafeDir(dir string) error {
	// Check every existing ancestor before creating the leaf directory.
	for cur := filepath.Dir(dir); ; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		if err == nil {
			if !fi.IsDir() || isReparse(fi) {
				return errors.New("launchlog: refusing symlink ancestor")
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if filepath.Dir(cur) == cur {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return verifyExistingSafeDir(dir)
}

var (
	urlQueryPattern = regexp.MustCompile(`(https?://[^\s?#]+)\?[^\s"'\x60<>]*`)
	secretKVPattern = regexp.MustCompile(`(?i)\b(access_?token|refresh_?token|authorization|password|passwd|secret|cellphone|phone|captcha|sms_?code|verify_?code|cookie|token)("\s*:\s*"|\s*[:=]\s*)(?:(?:Bearer|Basic)\s+)?([^\s,;}"']+)`)
)

func sanitizeLogBytes(p []byte) []byte {
	if len(p) == 0 {
		return nil
	}
	truncated := false
	if len(p) > maxLineBytes {
		p = p[:maxLineBytes]
		truncated = true
	}
	var b bytes.Buffer
	b.Grow(len(p) + 16)
	for _, c := range p {
		switch {
		case c == '\n' || c == '\t' || c >= 0x20 && c != 0x7f:
			b.WriteByte(c)
		case c == '\r':
			// Normalize CRLF to LF.
		default:
			b.WriteByte(' ')
		}
	}
	s := b.String()
	s = urlQueryPattern.ReplaceAllString(s, "$1?<redacted>")
	s = secretKVPattern.ReplaceAllString(s, "$1$2<redacted>")
	if truncated {
		s = strings.TrimRight(s, "\n") + " ...<truncated>\n"
	}
	return []byte(s)
}
