//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later

package gameinstall

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"sort"
	"unsafe"

	"golang.org/x/sys/windows"
)

// winFileStandardInfo 对应 Win32 FILE_STANDARD_INFO（FileStandardInfo = 1）。
type winFileStandardInfo struct {
	AllocationSize int64
	EndOfFile      int64
	NumberOfLinks  uint32
	DeletePending  byte
	Directory      byte
	_              [2]byte
}

// winFileIDInfo 对应 Win32 FILE_ID_INFO（FileIdInfo = 18）。
type winFileIDInfo struct {
	VolumeSerialNumber uint64
	FileID             [16]byte
}

// winFileCompressionInfo 对应 Win32 FILE_COMPRESSION_INFO（FileCompressionInfo = 8）。
type winFileCompressionInfo struct {
	CompressedFileSize   int64
	CompressionFormat    uint16
	CompressionUnitShift byte
	ChunkShift           byte
	ClusterShift         byte
	_                    [3]byte
}

func usageValidateRoot(root string) error {
	return txnAbsoluteSafe(root)
}

func usageCheckSafePath(dirRoot *os.Root, rel string) error {
	err := txnSafe(dirRoot, rel, true)
	if errors.Is(err, os.ErrNotExist) {
		return err
	}
	return wrapUsageErr(err)
}

func usageIsReparse(fi os.FileInfo) bool {
	return txnReparse(fi) || fi.Mode()&os.ModeIrregular != 0
}

// walkUsageRoot 使用 os.Root 与显式目录栈遍历安装目录，逐级校验句柄与重解析点属性，
// 拒绝符号链接、联接点与任何越界路径；不限制硬链接计数，交由调用方按文件身份去重。
func walkUsageRoot(ctx context.Context, dirRoot *os.Root, visit func(rel string, st usageStat)) error {
	stack := []string{"."}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		dirRel := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if dirRel != "." {
			fi, err := dirRoot.Lstat(dirRel)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return wrapUsageErr(err)
			}
			if usageIsReparse(fi) || !fi.IsDir() {
				return ErrUnsafeTarget
			}
		}

		dirFile, err := dirRoot.Open(dirRel)
		if errors.Is(err, os.ErrNotExist) {
			if dirRel == "." {
				return err
			}
			continue
		}
		if err != nil {
			return wrapUsageErr(err)
		}

		var dirInfo windows.ByHandleFileInformation
		if herr := windows.GetFileInformationByHandle(windows.Handle(dirFile.Fd()), &dirInfo); herr != nil {
			dirFile.Close()
			return herr
		}
		if dirInfo.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			dirInfo.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			dirFile.Close()
			return ErrUnsafeTarget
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
			name := entry.Name()
			if name == "" || name == "." || name == ".." {
				continue
			}
			childRel := name
			if dirRel != "." {
				childRel = dirRel + "/" + name
			}

			fi, err := dirRoot.Lstat(childRel)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return wrapUsageErr(err)
			}
			// 无论文件还是目录，遇到符号链接、联接点或非常规对象立即拒绝。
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

			f, err := dirRoot.Open(childRel)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return wrapUsageErr(err)
			}
			st, serr := usageInspectHandle(f)
			f.Close()
			if serr != nil {
				return serr
			}
			visit(childRel, st)
		}

		for i := len(subdirs) - 1; i >= 0; i-- {
			stack = append(stack, subdirs[i])
		}
	}
	return nil
}

// usageInspectHandle 从已打开的文件句柄读取逻辑大小、真实磁盘分配大小及文件身份，
// 拒绝目录、重解析点与非磁盘句柄，并允许硬链接（NumberOfLinks > 1）以便上层去重。
func usageInspectHandle(f *os.File) (usageStat, error) {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
			fi, serr := f.Stat()
			if serr != nil {
				return usageStat{}, serr
			}
			if !fi.Mode().IsRegular() {
				return usageStat{}, ErrUnsafeTarget
			}
			size := max(fi.Size(), 0)
			return usageStat{logical: size, allocated: size}, nil
		}
		return usageStat{}, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return usageStat{}, ErrUnsafeTarget
	}
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return usageStat{}, ErrUnsafeTarget
	}

	logical := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if logical < 0 {
		logical = 0
	}
	allocated := logical

	var std winFileStandardInfo
	if err := windows.GetFileInformationByHandleEx(
		h,
		windows.FileStandardInfo,
		(*byte)(unsafe.Pointer(&std)),
		uint32(unsafe.Sizeof(std)),
	); err == nil {
		if std.Directory != 0 {
			return usageStat{}, ErrUnsafeTarget
		}
		if std.EndOfFile >= 0 {
			logical = std.EndOfFile
		}
		if std.AllocationSize >= 0 {
			allocated = std.AllocationSize
		}
	}

	// 对压缩或稀疏文件优先使用句柄级 CompressedFileSize，反映真实物理占用。
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_COMPRESSED|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0 {
		var comp winFileCompressionInfo
		if err := windows.GetFileInformationByHandleEx(
			h,
			windows.FileCompressionInfo,
			(*byte)(unsafe.Pointer(&comp)),
			uint32(unsafe.Sizeof(comp)),
		); err == nil && comp.CompressedFileSize >= 0 {
			allocated = comp.CompressedFileSize
		}
	}

	out := usageStat{
		logical:   logical,
		allocated: allocated,
	}

	var idInfo winFileIDInfo
	if err := windows.GetFileInformationByHandleEx(
		h,
		windows.FileIdInfo,
		(*byte)(unsafe.Pointer(&idInfo)),
		uint32(unsafe.Sizeof(idInfo)),
	); err == nil {
		out.id = usageFileID{
			vol: idInfo.VolumeSerialNumber,
			lo:  binary.LittleEndian.Uint64(idInfo.FileID[:8]),
			hi:  binary.LittleEndian.Uint64(idInfo.FileID[8:16]),
		}
		out.hasID = out.id.vol != 0 || out.id.hi != 0 || out.id.lo != 0
		return out, nil
	}

	out.id = usageFileID{
		vol: uint64(info.VolumeSerialNumber),
		hi:  uint64(info.FileIndexHigh),
		lo:  uint64(info.FileIndexLow),
	}
	out.hasID = out.id.vol != 0 || out.id.hi != 0 || out.id.lo != 0
	return out, nil
}
