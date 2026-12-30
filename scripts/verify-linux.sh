#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
set -euo pipefail
version=${1:?missing version}
mode=${2:-auto}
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

# 系统 GStreamer 和 libnice 在 GTK 初始化后解析这些符号，旧发行版的播放测试覆盖不到。
nm -D --defined-only "$gtk/libglib-2.0.so.0" | grep ' T g_sort_array$'
nm -D --defined-only "$gtk/libgio-2.0.so.0" | grep ' T g_ip_tos_message_get_type$'
# 更新包内运行库时，校验整组 ELF 仍符合最低 glibc 版本要求。
glibc=$(readelf --version-info "$archive/bin/oddward" "$gtk"/*.so.* | grep -oE 'GLIBC_[0-9.]+' | sort -Vu | tail -1)
if ! printf '%s\n' "$glibc" GLIBC_2.38 | sort -VC; then
    echo "Portable libraries require $glibc, exceeding GLIBC_2.38" >&2
    exit 1
fi

video=
case "$mode" in
    system|mixed|bundled-video)
        # 缓存视频在 GTK 初始化后才打开，能覆盖系统 GStreamer 与已加载 GLib 的兼容性。
        video="$work/bg.mp4"
        gst-launch-1.0 -q videotestsrc num-buffers=60 ! video/x-raw,width=160,height=96,framerate=15/1 \
            ! avenc_mpeg4 ! mp4mux ! filesink location="$video"
        if [[ $mode == bundled-video ]]; then mode=bundled; fi
        ;;
    bundled|auto) ;;
    *) echo "Unknown GTK test mode: $mode" >&2; exit 2 ;;
esac

test_window() {
    bash scripts/test-linux-package.sh "$mode" "$video" "$@"
}
test_window "$archive/bin/oddward"
test_window "$image" --appimage-extract-and-run
if [[ -r /dev/fuse && -w /dev/fuse ]] && command -v fusermount3 >/dev/null; then
    test_window "$image"
fi
