#!/bin/sh

ram_cache=/run/xhs-cache
disk_browser="${XDG_CACHE_HOME:-/app/cache}/xiaohongshu-mcp/browser"
ram_browser="$ram_cache/xiaohongshu-mcp/browser"

stage_browser() {
    [ "$(stat -f -c %T -- "$ram_cache" 2>/dev/null)" = tmpfs ] || return 1

    # The image ships one browser version. Leave its resources on disk and copy
    # only the large executable whose file-backed mappings stalled on this VPS.
    set -- "$disk_browser"/*/chrome
    [ "$#" -eq 1 ] && [ -x "$1" ] || return 1
    chrome=$1
    version_dir=${chrome%/*}
    ram_chrome="$ram_browser/${version_dir##*/}/chrome"

    mkdir -p -- "$ram_browser" &&
        cp -as -- "$disk_browser/." "$ram_browser/" &&
        rm -- "$ram_chrome" &&
        cp --reflink=never --preserve=mode -- "$chrome" "$ram_chrome"
}

if stage_browser; then
    export XDG_CACHE_HOME="$ram_cache"
else
    if [ "$(stat -f -c %T -- "$ram_cache" 2>/dev/null)" = tmpfs ]; then
        rm -rf -- "$ram_browser"
    fi
    echo "无法将 Chromium 放入 tmpfs，继续使用镜像自带的磁盘缓存" >&2
fi

exec "$@"
