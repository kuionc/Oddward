// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nerv-base/Oddward/internal/gameres"
)

// Legacy branch used by the pre-1.6 historical fixtures.
const bootstrapBranch = "PC_150"

func preloadSystemPut(t *testing.T, root, name string, data []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func adapterObject(data []byte) gameres.Object {
	return gameres.Object{MD5: fmt.Sprintf("%x", md5.Sum(data)), Size: int64(len(data))}
}

// This original fixture emits only literal HDIFF13 output. No private data or reference code is used.
func adapterPacked(n uint64, tagBits uint) []byte {
	var tail []byte
	for n >= uint64(1)<<(7-tagBits) {
		tail = append(tail, byte(n&127))
		n >>= 7
	}
	first := byte(n)
	if len(tail) > 0 {
		first |= 1 << (7 - tagBits)
	}
	out := []byte{first}
	for i := len(tail) - 1; i >= 0; i-- {
		b := tail[i]
		if i > 0 {
			b |= 128
		}
		out = append(out, b)
	}
	return out
}
func adapterLiteral(old, new []byte) []byte {
	out := []byte("HDIFF13&\x00")
	for _, n := range []int{len(new), len(old), 0} {
		out = append(out, adapterPacked(uint64(n), 0)...)
	}
	var rle []byte
	if len(new) > 0 {
		rle = adapterPacked(uint64(len(new)-1), 2)
	}
	for _, n := range []int{0, len(rle), 0, len(new)} {
		out = append(out, adapterPacked(uint64(n), 0)...)
		out = append(out, 0)
	}
	out = append(out, rle...)
	return append(out, new...)
}
func adapterAppendBytePatch(oldSize int, suffix byte) []byte {
	out := []byte("HDIFF13&\x00")
	for _, n := range []int{oldSize + 1, oldSize, 1} {
		out = append(out, adapterPacked(uint64(n), 0)...)
	}
	cover := append([]byte{0, 0}, adapterPacked(uint64(oldSize), 0)...)
	control := adapterPacked(uint64(oldSize), 2)
	for _, n := range []int{len(cover), len(control), 0, 1} {
		out = append(out, adapterPacked(uint64(n), 0)...)
		out = append(out, 0)
	}
	out = append(out, cover...)
	out = append(out, control...)
	return append(out, suffix)
}

func adapterCAS(id gameres.Object) gameres.Source {
	return gameres.Source{Kind: gameres.SourceCAS, Object: id, Size: id.Size}
}
