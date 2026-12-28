// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package gallery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Test hooks; production uses the Linux filesystem APIs directly.
var (
	freeSpaceFn        = linuxFreeSpace
	archiveReserveHook = ArchiveFreeReserveBytes
)

// defaultHomeDir resolves the current user's home without following a
// symlinked HOME environment value beyond what the OS already exposes.
func defaultHomeDir() (string, error) {
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" && filepath.IsAbs(home) {
		return filepath.Clean(home), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if err == nil {
			err = errors.New("home directory unavailable")
		}
		return "", err
	}
	return filepath.Clean(home), nil
}

// xdgUserDir reads XDG_PICTURES_DIR or XDG_VIDEOS_DIR from user-dirs.dirs,
// falling back to the conventional directory under HOME.
func xdgUserDir(key, fallback string) (string, error) {
	home, err := defaultHomeDir()
	if err != nil {
		return "", err
	}
	configBase := os.Getenv("XDG_CONFIG_HOME")
	if configBase == "" || !filepath.IsAbs(configBase) {
		configBase = filepath.Join(home, ".config")
	}
	if data, err := os.ReadFile(filepath.Join(filepath.Clean(configBase), "user-dirs.dirs")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			eq := strings.IndexByte(line, '=')
			if eq < 0 || strings.TrimSpace(line[:eq]) != key {
				continue
			}
			value := strings.TrimSpace(line[eq+1:])
			if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
			value = strings.ReplaceAll(value, "${HOME}", home)
			value = strings.ReplaceAll(value, "$HOME", home)
			if value != "" && filepath.IsAbs(value) && !strings.ContainsRune(value, 0) {
				return filepath.Clean(value), nil
			}
		}
	}
	return filepath.Join(home, fallback), nil
}

// DefaultPicturesDir resolves the user's Pictures directory from XDG user
// directories, falling back to $HOME/Pictures.
func DefaultPicturesDir() (string, error) {
	return xdgUserDir("XDG_PICTURES_DIR", "Pictures")
}

// DefaultVideosDir resolves the user's Videos directory from XDG user
// directories, falling back to $HOME/Videos.
func DefaultVideosDir() (string, error) {
	return xdgUserDir("XDG_VIDEOS_DIR", "Videos")
}

// DefaultArchiveDir returns <Pictures>/Oddward/Gallery.
func DefaultArchiveDir() (string, error) {
	pics, err := DefaultPicturesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(pics, "Oddward", "Gallery"), nil
}

// ValidPathSyntax verifies that path is an ordinary absolute local Linux path
// without control characters or traversal components.
func ValidPathSyntax(path string) error {
	if len(path) == 0 || len(path) > 32768 || !utf8.ValidString(path) {
		return fmt.Errorf("%w: expected an ordinary absolute local Linux path", ErrUnsafePath)
	}
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "//") || strings.ContainsRune(path, 0) {
		return fmt.Errorf("%w: expected an ordinary absolute local Linux path", ErrUnsafePath)
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: unsupported control character in path", ErrUnsafePath)
		}
	}
	for _, part := range strings.Split(path, "/") {
		if part == "." || part == ".." {
			return fmt.Errorf("%w: path traversal component is not allowed", ErrUnsafePath)
		}
	}
	return nil
}

// NormalizeRelativePath converts a relative path under a source root into a
// clean slash-separated form and rejects traversal or rooted paths.
func NormalizeRelativePath(rel string) (string, error) {
	if rel == "" || !utf8.ValidString(rel) || strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("%w: empty or invalid relative path", ErrUnsafePath)
	}
	slashed := strings.ReplaceAll(rel, `\`, `/`)
	if strings.HasPrefix(slashed, "/") || strings.Contains(slashed, ":") {
		return "", fmt.Errorf("%w: relative path must not be rooted", ErrUnsafePath)
	}
	for _, rawPart := range strings.Split(slashed, "/") {
		if rawPart == "." || rawPart == ".." {
			return "", fmt.Errorf("%w: traversal segment in relative path", ErrUnsafePath)
		}
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(slashed)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("%w: relative path escapes root", ErrUnsafePath)
	}
	for _, part := range strings.Split(clean, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("%w: invalid relative path segment", ErrUnsafePath)
		}
		if strings.ContainsAny(part, `:*?<>|"`) {
			return "", fmt.Errorf("%w: invalid characters in relative path", ErrUnsafePath)
		}
		for _, r := range part {
			if r < 0x20 || r == 0x7f {
				return "", fmt.Errorf("%w: invalid control character in relative path", ErrUnsafePath)
			}
		}
	}
	return clean, nil
}

func joinNormalized(root, rel string) string {
	if root == "" || rel == "" {
		return ""
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// checkLocalPath validates every existing ancestor of path, rejecting symbolic
// links and non-directory ancestors. Missing app-owned components are allowed
// when allowMissing is set.
func checkLocalPath(ctx context.Context, path string, wantDir bool, allowMissing bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := ValidPathSyntax(path); err != nil {
		return "", err
	}
	clean := filepath.Clean(path)
	if clean == "/" {
		if !wantDir {
			return "", fmt.Errorf("%w: file path cannot be the filesystem root", ErrUnsafePath)
		}
		return clean, nil
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	current := "/"
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		var st unix.Stat_t
		err := unix.Lstat(current, &st)
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			if allowMissing {
				return clean, nil
			}
			return "", &os.PathError{Op: "lstat", Path: current, Err: os.ErrNotExist}
		}
		if err != nil {
			return "", err
		}
		mode := st.Mode & unix.S_IFMT
		if mode == unix.S_IFLNK {
			return "", fmt.Errorf("%w: symbolic link rejected", ErrUnsafePath)
		}
		isLeaf := i == len(parts)-1
		if !isLeaf || wantDir {
			if mode != unix.S_IFDIR {
				return "", fmt.Errorf("%w: ancestor must be a directory", ErrUnsafePath)
			}
			continue
		}
		if mode != unix.S_IFREG {
			return "", fmt.Errorf("%w: expected regular file", ErrUnsafePath)
		}
		if st.Nlink != 1 {
			return "", fmt.Errorf("%w: linked file rejected", ErrUnsafePath)
		}
	}
	return clean, nil
}

// checkSafeSubpath verifies that rel stays inside root and that no component
// from root down to the leaf is a symbolic link.
func checkSafeSubpath(ctx context.Context, root, rel string, wantDir bool, allowMissing bool) (string, error) {
	normRel, err := NormalizeRelativePath(rel)
	if err != nil {
		return "", err
	}
	cleanRoot := filepath.Clean(root)
	full := joinNormalized(cleanRoot, normRel)
	if !isWithinRoot(cleanRoot, full) {
		return "", fmt.Errorf("%w: path escapes root", ErrUnsafePath)
	}
	return checkLocalPath(ctx, full, wantDir, allowMissing)
}

func isWithinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

type fileStat struct {
	Size       int64
	ModifiedAt time.Time
	Identity   string
	Links      uint32
	Reparse    bool
	IsDir      bool
}

func fileStatFromUnix(st *unix.Stat_t) fileStat {
	mode := st.Mode & unix.S_IFMT
	return fileStat{
		Size:       st.Size,
		ModifiedAt: time.Unix(st.Mtim.Sec, st.Mtim.Nsec).UTC(),
		Identity:   fmt.Sprintf("%x:%x", uint64(st.Dev), uint64(st.Ino)),
		Links:      uint32(st.Nlink),
		Reparse:    mode == unix.S_IFLNK,
		IsDir:      mode == unix.S_IFDIR,
	}
}

// statRegularFile reads file identity, size, link count and modification time
// without following symbolic links.
func statRegularFile(path string) (fileStat, error) {
	var lst unix.Stat_t
	if err := unix.Lstat(path, &lst); err != nil {
		return fileStat{}, err
	}
	if lst.Mode&unix.S_IFMT != unix.S_IFREG {
		return fileStatFromUnix(&lst), nil
	}
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			fs := fileStatFromUnix(&lst)
			fs.Reparse = true
			return fs, nil
		}
		return fileStat{}, err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fileStat{}, err
	}
	if st.Dev != lst.Dev || st.Ino != lst.Ino {
		return fileStat{}, ErrFileUnstable
	}
	return fileStatFromUnix(&st), nil
}

// statOpenFile queries identity and mtime directly from an already-open file
// descriptor so callers can detect concurrent replacement/modification.
func statOpenFile(f *os.File) (fileStat, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return fileStat{}, err
	}
	return fileStatFromUnix(&st), nil
}

func linuxFreeSpace(path string) (int64, error) {
	probe := path
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	var st unix.Statfs_t
	if err := unix.Statfs(probe, &st); err != nil {
		return 0, err
	}
	block := uint64(st.Bsize)
	if block == 0 {
		return 0, nil
	}
	avail := uint64(st.Bavail)
	if avail > uint64(math.MaxInt64)/block {
		return math.MaxInt64, nil
	}
	return int64(avail * block), nil
}

// replaceFile atomically publishes a same-volume staged file onto destination
// and flushes the containing directory.
func replaceFile(stage, destination string) error {
	if err := os.Rename(stage, destination); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// replaceFileNoFlush atomically replaces a regenerable cache file without a
// directory fsync barrier on every thumbnail.
func replaceFileNoFlush(stage, destination string) error {
	return os.Rename(stage, destination)
}

// isTransientFileContention reports Linux rename contention errors. Rename
// replaces atomically on Linux, so there are no Windows sharing violations.
func isTransientFileContention(err error) bool {
	return errors.Is(err, unix.EINTR)
}

func isDirReparse(path string) (bool, error) {
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		return false, err
	}
	return st.Mode&unix.S_IFMT == unix.S_IFLNK, nil
}
