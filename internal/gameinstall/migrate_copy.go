//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

type migrationCopy struct {
	source, destination, stage *os.Root
	stageName, target          string
	emit                       func(int64)
}

// 使用卷 GUID 路径，同卷改名时拒绝覆盖并发创建的同名项。
func migrationMove(root *os.Root, from, to string) error {
	if err := txnSafe(root, from, false); err != nil {
		return err
	}
	if err := txnSafe(root, to, true); err != nil {
		return err
	}
	dir, err := txnGUIDRootPath(root)
	if err != nil {
		return err
	}
	oldName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(from)))
	if err != nil {
		return err
	}
	newName, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(to)))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(oldName, newName, windows.MOVEFILE_WRITE_THROUGH)
}

// 已完成文件只读复核；新文件在独立临时文件中落盘，同卷改名后重新打开并全量校验。
func (job migrationCopy) file(ctx context.Context, out *os.Root, name string, st txnStamp, want InstallTarget, exists bool) (txnStamp, error) {
	src, dst, target := job.source, job.destination, job.target
	if !exists && out != job.stage {
		return txnStamp{}, ErrUnsafeTarget
	}
	if err := txnSafe(src, name, false); err != nil {
		return txnStamp{}, err
	}
	f, err := src.Open(name)
	if err != nil {
		return txnStamp{}, err
	}
	defer f.Close()
	if before, err := txnHandleStamp(f); err != nil || before != st {
		return txnStamp{}, ErrStaleState
	}
	var reader io.Reader = f
	if strings.EqualFold(name, migrationPointer) {
		if _, err := txnStatStamp(src, "NTELauncher/WPGameClientSDK_64.dll"); err != nil {
			return txnStamp{}, err
		}
		reader = strings.NewReader(migrationBridge(target))
	}
	if err := txnSafe(out, name, true); err != nil {
		return txnStamp{}, err
	}
	if err := out.MkdirAll(path.Dir(name), 0700); err != nil {
		return txnStamp{}, err
	}
	var tmp *os.File
	var temp string
	if !exists {
		temp = ".oddward/" + rand.Text() + ".part"
		if err := txnSafe(dst, ".oddward", false); err != nil {
			return txnStamp{}, err
		}
		tmp, err = dst.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return txnStamp{}, err
		}
		defer func() {
			if tmp != nil {
				tmp.Close()
			}
			if temp != "" {
				_ = dst.Remove(temp)
			}
		}()
	}
	hash := md5.New()
	buf := txnBufPool.Get().(*[]byte)
	defer txnBufPool.Put(buf)
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return txnStamp{}, err
		}
		n, readErr := reader.Read(*buf)
		if n > 0 {
			chunk := (*buf)[:n]
			if tmp != nil {
				if _, err := tmp.Write(chunk); err != nil {
					return txnStamp{}, err
				}
			}
			hash.Write(chunk)
			size += int64(n)
			job.emit(int64(n))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return txnStamp{}, readErr
		}
	}
	if after, err := txnHandleStamp(f); err != nil || after != st {
		return txnStamp{}, ErrStaleState
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if size != migrationSize(name, target, st) || want.Path != "" && (want.MD5 != digest || want.Size != size) {
		return txnStamp{}, ErrStaleState
	}
	if err := ctx.Err(); err != nil {
		return txnStamp{}, err
	}
	if tmp != nil {
		if err := tmp.Sync(); err != nil {
			return txnStamp{}, err
		}
		if err := tmp.Close(); err != nil {
			return txnStamp{}, err
		}
		tmp = nil
		if _, err := out.Lstat(name); !os.IsNotExist(err) {
			return txnStamp{}, ErrUnsafeTarget
		}
		if err := migrationMove(dst, temp, job.stageName+"/"+name); err != nil {
			return txnStamp{}, err
		}
		temp = ""
	}
	got, stamp, err := txnIdentityLedger(ctx, out, name, nil, nil)
	if err != nil {
		return txnStamp{}, err
	}
	if got.MD5 != digest || got.Size != size {
		return txnStamp{}, ErrStaleState
	}
	return stamp, nil
}
