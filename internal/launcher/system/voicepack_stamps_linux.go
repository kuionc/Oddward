// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"os"
	"syscall"

	"github.com/nerv-base/Oddward/internal/voicepack"
)

func voiceHandleInfo(f *os.File) (voiceHandleIdentity, int64, error) {
	info, err := f.Stat()
	if err != nil {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	if !info.Mode().IsRegular() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return voiceHandleIdentity{}, 0, voicepack.ErrPathUnsafe
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	if st.Nlink != 1 {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	size := info.Size()
	if size < 0 {
		return voiceHandleIdentity{}, 0, errVoiceStampSkip
	}
	return voiceHandleIdentity{
		Dev:       uint64(st.Dev),
		Ino:       uint64(st.Ino),
		MtimeUnix: st.Mtim.Sec*1_000_000_000 + st.Mtim.Nsec,
		CtimeUnix: st.Ctim.Sec*1_000_000_000 + st.Ctim.Nsec,
	}, size, nil
}
