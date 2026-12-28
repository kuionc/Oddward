// SPDX-License-Identifier: GPL-3.0-or-later
//go:build linux

package gamedl

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"syscall"

	"github.com/nerv-base/Oddward/internal/gameres"
)

type linuxBlobInfo struct {
	Dev, Ino     uint64
	Size         int64
	Mtime, Ctime int64
}

func stampHasIdentity(s BlobStamp) bool {
	return s.Ino != 0
}

func blobInfoForFile(f *os.File, obj gameres.Object) (linuxBlobInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return linuxBlobInfo{}, err
	}
	if !info.Mode().IsRegular() {
		return linuxBlobInfo{}, failure(ErrPathUnsafe, "blob file type", obj.String(), nil)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return linuxBlobInfo{}, failure(ErrPathUnsafe, "blob identity", obj.String(), nil)
	}
	if st.Nlink != 1 {
		return linuxBlobInfo{}, failure(ErrPathUnsafe, "hardlinked blob", obj.String(), nil)
	}
	if info.Size() != obj.Size {
		return linuxBlobInfo{}, failure(ErrChecksum, "blob size", obj.String(), nil)
	}
	return linuxBlobInfo{
		Dev:   uint64(st.Dev),
		Ino:   st.Ino,
		Size:  info.Size(),
		Mtime: st.Mtim.Nano(),
		Ctime: st.Ctim.Nano(),
	}, nil
}

func computeBlobStamp(f *os.File, obj gameres.Object) (BlobStamp, error) {
	before, err := blobInfoForFile(f, obj)
	if err != nil {
		return BlobStamp{}, err
	}
	h := md5.New()
	if obj.Size > 0 {
		var buf [blobSampleBytes]byte
		headLen := min(int64(blobSampleBytes), obj.Size)
		if err := readAtFull(f, buf[:headLen], 0); err != nil {
			return BlobStamp{}, classify("blob sample", obj.String(), err)
		}
		h.Write(buf[:headLen])
		if obj.Size > blobSampleBytes {
			tailStart := max(int64(blobSampleBytes), obj.Size-blobSampleBytes)
			tailLen := obj.Size - tailStart
			if err := readAtFull(f, buf[:tailLen], tailStart); err != nil {
				return BlobStamp{}, classify("blob sample", obj.String(), err)
			}
			h.Write(buf[:tailLen])
		}
	}
	after, err := blobInfoForFile(f, obj)
	if err != nil {
		return BlobStamp{}, err
	}
	if before != after {
		return BlobStamp{}, failure(ErrChecksum, "blob changed during stamp", obj.String(), nil)
	}
	return BlobStamp{
		ChangeTime: before.Ctime,
		MD5:        obj.MD5,
		Size:       obj.Size,
		MtimeUnix:  before.Mtime,
		SampleMD5:  hex.EncodeToString(h.Sum(nil)),
		Dev:        before.Dev,
		Ino:        before.Ino,
	}, nil
}

func checkSingleLink(f *os.File, path, op string) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return failure(ErrPathUnsafe, op, path, nil)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return failure(ErrPathUnsafe, "blob identity", path, nil)
	}
	if st.Nlink != 1 {
		return failure(ErrPathUnsafe, "hardlinked blob", path, nil)
	}
	return nil
}

func rootDevice(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, errors.New("missing root identity")
	}
	return uint64(st.Dev), nil
}

func sameVolumeAndStamp(dstRoot, srcRoot string, stamp BlobStamp) bool {
	dstDev, err := rootDevice(dstRoot)
	if err != nil {
		return false
	}
	srcDev, err := rootDevice(srcRoot)
	return err == nil && srcDev == dstDev && srcDev == stamp.Dev
}

func checkBlobFile(f *os.File, obj gameres.Object) error {
	_, err := blobInfoForFile(f, obj)
	return err
}
