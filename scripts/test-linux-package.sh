#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# 在独立 X11 桌面中检查窗口、实际加载的库以及缓存视频解码。
set -euo pipefail

mode=$1
video=$2
shift 2
sandbox=$(mktemp -d)
mkdir -m 700 "$sandbox/run" "$sandbox/tmp"
if [[ -n $video ]]; then
    mkdir -p "$sandbox/config/oddward" "$sandbox/cache/oddward/cache/launcher-media"
    echo '{"theme":"classic"}' > "$sandbox/config/oddward/radio.json"
    cp "$video" "$sandbox/cache/oddward/cache/launcher-media/bg.mp4"
fi

# 启动器和 Proton 均不能依赖测试工具专用的库目录。
env -u LD_LIBRARY_PATH -u LD_PRELOAD -u GST_REGISTRY_FORK -u GST_REGISTRY -u GST_REGISTRY_1_0 \
    HOME="$sandbox" XDG_CONFIG_HOME="$sandbox/config" XDG_DATA_HOME="$sandbox/data" \
    XDG_CACHE_HOME="$sandbox/cache" XDG_RUNTIME_DIR="$sandbox/run" TMPDIR="$sandbox/tmp" \
    GDK_BACKEND=x11 GSK_RENDERER=cairo GTK_A11Y=none GST_DEBUG=2,appsink:5 GST_DEBUG_NO_COLOR=1 \
    "$@" --account-backend memory >"$sandbox/launcher.log" 2>&1 &
pid=$!
ui=$pid
cleanup() {
    if (( $? != 0 )); then tail -60 "$sandbox/launcher.log" >&2; fi
    # 解包运行时先退出子进程，由 AppImage 父进程回收解包目录。
    kill "$ui" 2>/dev/null || true
    for _ in {1..30}; do
        kill -0 "$ui" 2>/dev/null || break
        sleep 0.1
    done
    if grep -zFxq "HOME=$sandbox" "/proc/$ui/environ" 2>/dev/null; then
        kill -KILL "$ui" 2>/dev/null || true
    fi
    wait "$pid" || true
    # FUSE 在应用退出后异步卸载，等待挂载目录消失。
    for _ in {1..50}; do
        compgen -G "$sandbox/tmp/.mount_*" >/dev/null || break
        sleep 0.1
    done
    rm -rf --one-file-system -- "$sandbox"
}
trap cleanup EXIT

check_lib() {
    local lib=$1 source=$2
    if ! grep -Fq "/$lib" "/proc/$ui/maps"; then
        echo "Missing loaded library: $lib" >&2
        exit 1
    fi
    local actual=system
    if grep -Fq "$prefix/lib/oddward/gtk/$lib" "/proc/$ui/maps"; then actual=bundled; fi
    if [[ $source != auto && $actual != "$source" ]]; then
        echo "Expected $source $lib, got $actual" >&2
        exit 1
    fi
}

for _ in {1..150}; do
    kill -0 "$pid" 2>/dev/null || break
    if window=$(xdotool search --onlyvisible --limit 1 --name '^Oddward$'); then
        candidate=$(xdotool getwindowpid "$window")
        grep -zFxq "HOME=$sandbox" "/proc/$candidate/environ"
        ui=$candidate
        exe=$(readlink "/proc/$ui/exe")
        prefix=$(dirname "$(dirname "$exe")")
        test -s "$prefix/lib/oddward/cnhelper.exe"
        # Proton 继承启动器环境，不能带入便携包的库搜索路径。
        if grep -zEq '^(APPDIR|APPIMAGE|LD_LIBRARY_PATH|LD_PRELOAD)=' "/proc/$ui/environ"; then
            echo 'Unexpected AppImage or library search path in launcher environment' >&2
            exit 1
        fi
        gtk=$mode
        glib=$mode
        if [[ $mode == mixed ]]; then gtk=bundled; glib=system; fi
        check_lib libgtk-4.so.1 "$gtk"
        for lib in libglib-2.0.so.0 libgobject-2.0.so.0 libgmodule-2.0.so.0 libgio-2.0.so.0; do
            check_lib "$lib" "$glib"
        done
        if [[ $mode == bundled ]]; then
            for lib in libpango-1.0.so.0 libcairo.so.2 libselinux.so.1 libpcre2-8.so.0 libmount.so.1 libblkid.so.1 libatomic.so.1; do
                check_lib "$lib" bundled
            done
        fi
        if [[ -n $video ]]; then
            for _ in {1..150}; do
                grep -q 'appsink.*dequeued buffer' "$sandbox/launcher.log" && break
                kill -0 "$ui" 2>/dev/null || break
                sleep 0.1
            done
            if ! grep -q 'appsink.*dequeued buffer' "$sandbox/launcher.log"; then
                echo 'GStreamer did not deliver a decoded video frame' >&2
                exit 1
            fi
            check_lib libgstreamer-1.0.so.0 system
            echo 'GStreamer delivered a decoded frame from the cached MP4'
        fi
        # 可选插件加载失败时主视频仍可能解码成功，冷启动日志也必须通过检查。
        if grep -E 'undefined symbol|g_sort_array|g_ip_tos_message_get_type' "$sandbox/launcher.log" >&2; then
            exit 1
        fi
        echo "Oddward passed $mode GTK verification from $prefix"
        exit 0
    fi
    sleep 0.1
done
echo 'Oddward window did not open' >&2
exit 1
