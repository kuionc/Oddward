#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
set -euo pipefail
version=${1:?missing version}
out="$PWD/artifacts/linux/$version"
image="$out/Oddward-$version-x86_64.AppImage"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

(cd "$out" && sha256sum -c SHA256SUMS.txt)
tar -xzf "$out/oddward-$version-linux-amd64.tar.gz" -C "$work"
(cd "$work" && "$image" --appimage-extract >/dev/null)
archive="$work/oddward-$version"
app="$work/squashfs-root"

# 整个公共目录必须相同，镜像额外携带运行时声明。
diff -qr -x appimage-runtime.LICENSE "$archive" "$app/usr"
test -s "$app/usr/share/licenses/appimage-runtime.LICENSE"
test -s "$app/usr/share/licenses/oddward/Oddward.LICENSE.txt"
test -s "$app/.DirIcon"
desktop-file-validate "$app/org.oddward.Oddward.desktop"
file "$archive/lib/oddward/cnhelper.exe" | grep -E 'PE32\+.*x86-64'
file "$archive/bin/oddward" | grep -E 'ELF 64-bit.*x86-64'

bash scripts/test-linux-package.sh "$archive/bin/oddward"
bash scripts/test-linux-package.sh "$image" --appimage-extract-and-run
if [[ -r /dev/fuse && -w /dev/fuse ]] && command -v fusermount3 >/dev/null; then
    bash scripts/test-linux-package.sh "$image"
fi
