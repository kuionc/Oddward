//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func usageValidateRoot(root string) error {
	if !filepath.IsAbs(root) {
		return ErrUnsafeTarget
	}
	clean := filepath.Clean(root)
	cur := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(clean, cur), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return ErrUnsafeTarget
		}
	}
	return nil
}

func usageCheckSafePath(dirRoot *os.Root, rel string) error {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, `\`) {
		return ErrUnsafeTarget
	}
	parts := strings.Split(rel, "/")
	cur := ""
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return ErrUnsafeTarget
		}
		if cur == "" {
			cur = part
		} else {
			cur += "/" + part
		}
		fi, err := dirRoot.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err != nil {
			return wrapUsageErr(err)
		}
		if usageIsReparse(fi) {
			return ErrUnsafeTarget
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return ErrUnsafeTarget
		}
	}
	return nil
}

func usageIsReparse(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}

func walkUsageRoot(ctx context.Context, dirRoot *os.Root, visit func(rel string, st usageStat)) error {
	stack := []string{"."}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		dirRel := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		dirFile, err := dirRoot.Open(dirRel)
		if err != nil {
			return wrapUsageErr(err)
		}
		entries, rerr := dirFile.ReadDir(-1)
		dirFile.Close()
		if rerr != nil {
			return rerr
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		var subdirs []string
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			childRel := entry.Name()
			if dirRel != "." {
				childRel = dirRel + "/" + childRel
			}
			fi, err := dirRoot.Lstat(childRel)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return wrapUsageErr(err)
			}
			if usageIsReparse(fi) {
				return ErrUnsafeTarget
			}
			if fi.IsDir() {
				subdirs = append(subdirs, childRel)
				continue
			}
			if !fi.Mode().IsRegular() {
				return ErrUnsafeTarget
			}
			size := max(fi.Size(), 0)
			visit(childRel, usageStat{logical: size, allocated: size})
		}
		for i := len(subdirs) - 1; i >= 0; i-- {
			stack = append(stack, subdirs[i])
		}
	}
	return nil
}
