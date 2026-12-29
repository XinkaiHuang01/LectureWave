#!/bin/bash
# Keep source archives next to the installers. Only the licenses of the
# modules actually linked into the target belong in the app.
set -euo pipefail
cd "$(dirname "$0")/.."
arch=$1
dest=$2
shift 2
mkdir -p "$dest" release
bash scripts/media-sources.sh
cp build/deps/ffmpeg.tar.xz release/ffmpeg-8.1.4.tar.xz
cp build/deps/lame.tar.gz release/lame-3.100.tar.gz
bash scripts/media-sources.sh --verify-release
rm -f "$dest"/{ffmpeg.tar.xz,lame.tar.gz,media.sh,media-windows.sh,media-sources.sh,Media.txt}
cp build/deps/ffmpeg-8.1.4/COPYING.LGPLv2.1 "$dest/"
cp "build/deps/$arch/lame-3.100/COPYING" "$dest/LAME.txt"
python3 scripts/notices.py "$@" > "$dest/THIRD_PARTY_NOTICES.txt"
