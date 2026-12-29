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

# 检查每个库的直接依赖，覆盖开窗时尚未加载的模块。仅基础 ABI、字体和图形栈使用宿主库。
gtk="$archive/lib/oddward/gtk"
patchelf --print-needed "$archive/bin/oddward" "$gtk"/*.so.* | sort -u > "$work/needed"
while read -r lib; do
    case "$lib" in
        ld-linux-x86-64.so.2|libc.so.6|libdl.so.2|libpthread.so.0|libm.so.6|libgcc_s.so.1|libstdc++.so.6) continue ;;
        libfontconfig.so.1|libfreetype.so.6|libvulkan.so.1|libwayland-client.so.0|libwayland-egl.so.1) continue ;;
        libX11.so.6|libXcursor.so.1|libXdamage.so.1|libXext.so.6|libXfixes.so.3|libXi.so.6) continue ;;
        libXinerama.so.1|libXrandr.so.2|libXrender.so.1|libxcb-render.so.0|libxcb-shm.so.0|libxcb.so.1|libxkbcommon.so.0) continue ;;
    esac
    if [[ ! -s $gtk/$lib ]]; then
        echo "Missing portable dependency: $lib" >&2
        exit 1
    fi
done < "$work/needed"

bash scripts/test-linux-package.sh "$archive/bin/oddward"
bash scripts/test-linux-package.sh "$image" --appimage-extract-and-run
if [[ -r /dev/fuse && -w /dev/fuse ]] && command -v fusermount3 >/dev/null; then
    bash scripts/test-linux-package.sh "$image"
fi
