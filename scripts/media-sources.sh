#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
action=${1:-prepare}
if [[ $action == prepare ]]; then
 mkdir -p build/deps
 cd build/deps
elif [[ $action == --verify-release ]]; then
 cd release
else
 echo "Usage: $0 [--verify-release]" >&2
 exit 2
fi
fetch() {
  local file=$1
  if [[ $action == --verify-release ]]; then
   file=${2##*/}
  elif [[ ! -f $file ]]; then
   curl -fLSs --retry 3 "$2" -o "$file"
  fi
  echo "$3  $file" | shasum -a 256 -c -
}
fetch ffmpeg.tar.xz https://ffmpeg.org/releases/ffmpeg-8.1.4.tar.xz 8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
fetch lame.tar.gz https://downloads.sourceforge.net/project/lame/lame/3.100/lame-3.100.tar.gz ddfe36cab873794038ae2c1210557ad34857a4b6bdc515785d1da9e175b1da1e
if [[ $action == prepare && ! -d ffmpeg-8.1.4 ]]; then tar xf ffmpeg.tar.xz; fi
