#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# 在独立 X11 桌面中启动真实窗口，避免仅凭文件存在就认定内嵌 GTK 生效。
set -euo pipefail

sandbox=$(mktemp -d)
mkdir -m 700 "$sandbox/run" "$sandbox/tmp"

# 启动器和 Proton 均不能依赖测试工具专用的库目录。
env -u LD_LIBRARY_PATH HOME="$sandbox" XDG_CONFIG_HOME="$sandbox/config" XDG_DATA_HOME="$sandbox/data" \
    XDG_CACHE_HOME="$sandbox/cache" XDG_RUNTIME_DIR="$sandbox/run" TMPDIR="$sandbox/tmp" \
    GDK_BACKEND=x11 GSK_RENDERER=cairo GTK_A11Y=none \
    "$@" --account-backend memory >"$sandbox/launcher.log" 2>&1 &
pid=$!
ui=$pid
cleanup() {
    if (( $? != 0 )); then cat "$sandbox/launcher.log" >&2; fi
    # 解包运行时先退出子进程，由 AppImage 父进程回收解包目录。
    kill "$ui" 2>/dev/null || true
    wait "$pid" || true
    # FUSE 在应用退出后异步卸载，等待挂载目录消失。
    for _ in {1..50}; do
        compgen -G "$sandbox/tmp/.mount_*" >/dev/null || break
        sleep 0.1
    done
    rm -rf --one-file-system -- "$sandbox"
}
trap cleanup EXIT

for _ in {1..150}; do
    kill -0 "$pid" 2>/dev/null || break
    if window=$(xdotool search --onlyvisible --limit 1 --name '^Oddward$'); then
        candidate=$(xdotool getwindowpid "$window")
        grep -zFxq "HOME=$sandbox" "/proc/$candidate/environ"
        ui=$candidate
        exe=$(readlink "/proc/$ui/exe")
        prefix=$(dirname "$(dirname "$exe")")
        test -s "$prefix/lib/oddward/cnhelper.exe"
        # Proton 继承启动器环境，私有库搜索路径应仅存在于 ELF 内。
        if grep -zEq '^(APPDIR|APPIMAGE|LD_LIBRARY_PATH)=' "/proc/$ui/environ"; then
            echo 'Unexpected AppImage or library search path in launcher environment' >&2
            exit 1
        fi
        for lib in libgtk-4.so.1 libglib-2.0.so.0 libpango-1.0.so.0 libcairo.so.2 \
                   libgio-2.0.so.0 libselinux.so.1 libpcre2-8.so.0 libmount.so.1 libblkid.so.1; do
            if ! grep -Fq "$prefix/lib/oddward/gtk/$lib" "/proc/$ui/maps"; then
                echo "Did not load bundled $lib" >&2
                exit 1
            fi
        done
        echo "Oddward loaded bundled GTK from $prefix"
        exit 0
    fi
    sleep 0.1
done
echo 'Oddward window did not open' >&2
exit 1
