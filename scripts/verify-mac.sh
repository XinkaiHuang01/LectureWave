#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(plutil -extract version raw mygo.json)
variant=${1:-Universal}
scope=${2:-full}
if [[ $scope != full && $scope != --static-only ]]; then
 echo "Usage: $0 [Universal|arm64|x86_64] [--static-only]" >&2
 exit 2
fi
case "$variant" in
 Universal) expected='x86_64 arm64'; tests=${TEST_ARCHS:-$(uname -m)};;
 arm64|x86_64) expected=$variant; tests=$variant;;
 *) echo "Usage: $0 [Universal|arm64|x86_64] [--static-only]" >&2; exit 2;;
esac
mnt=$(mktemp -d "$PWD/build/_mount.XXXXXX")
hdiutil attach -readonly -nobrowse -mountpoint "$mnt" "release/LectureWave-$version-macOS-$variant.dmg"
trap 'hdiutil detach "$mnt"; rmdir "$mnt"' EXIT
test "$(readlink "$mnt/Applications")" = /Applications
test -f "$mnt/.DS_Store"
test -f "$mnt/.background.tiff"
tiffutil -info "$mnt/.background.tiff" 2>&1 | grep 'Image Width: 1200 Image Length: 576'
app="$mnt/LectureWave.app"
for key in CFBundleDisplayName CFBundleName CFBundleExecutable; do
 test "$(plutil -extract "$key" raw "$app/Contents/Info.plist")" = LectureWave
done
for key in CFBundleShortVersionString CFBundleVersion; do
 test "$(plutil -extract "$key" raw "$app/Contents/Info.plist")" = "$version"
done
codesign --verify --deep --strict "$app"
res="$app/Contents/Resources"
for file in dawn.png nocturne.png; do
 cmp "resources/$file" "$res/$file"
done
python3 - "$app" <<'PY'
from pathlib import Path
import sys
contents = Path(sys.argv[1]) / "Contents"
binary = (contents / "MacOS/LectureWave").read_bytes()
for name in ("dawn.png", "nocturne.png"):
    if (contents / "Resources" / name).read_bytes() in binary:
        raise SystemExit(f"{name} is also embedded in the executable")
for pattern in ("*.tar.xz", "*.tar.gz", "*.sh", "*.zip"):
    if any(contents.rglob(pattern)):
        raise SystemExit("Source archives and build scripts belong outside the app")
PY
bash scripts/media-sources.sh --verify-release
for file in THIRD_PARTY_NOTICES.txt COPYING.LGPLv2.1 LAME.txt; do
 test -s "$res/Licenses/$file"
done
bin="$app/Contents/Helpers"
libs="$app/Contents/Frameworks"
otool -L "$app/Contents/MacOS/LectureWave" | grep -F '/usr/lib/libsqlite3.dylib'
for exe in "$app/Contents/MacOS/LectureWave" "$bin/"{ffmpeg,ffprobe} "$libs/"*.dylib; do
 test "$(lipo -archs "$exe")" = "$expected"
 codesign --verify --strict "$exe"
 otool -arch all -l "$exe" | awk '/minos/{n++; if ($2!=13) exit 1} END{if(!n) exit 1}'
 otool -arch all -L "$exe" | awk '/^\t/{print $1}' | while read -r dep; do
  case $dep in
   /usr/lib/*|/System/Library/*) ;;
   @rpath/*) test -f "$libs/${dep#@rpath/}";;
   *) echo "Unexpected library: $dep" >&2; exit 1;;
  esac
 done
done
if [[ $scope == --static-only ]]; then
 echo "$variant package validated. Static checks only, no media tools executed."
 exit 0
fi
formats=$(sed -n 's/^const Demuxers = "\(.*\)"/\1/p' internal/media/files.go)
test -n "$formats"
mkdir -p build/samples
for ext in mp4 mov m4v mkv webm avi flv ts mts m2ts mpg mpeg wmv mp3 wav m4a aac flac ogg opus wma; do
 opts=(-vn -ar 48000)
 case "$ext" in
 flv) opts=(-ar 44100);;
 mts|m2ts) opts=(-f mpegts -c:a aac);;
 m4v) opts=(-f mp4 -c:a aac);;
 esac
 ffmpeg -v error -y -i internal/app/testdata/synthetic.m4a -t 1 "${opts[@]}" "build/samples/课堂 回放.$ext"
done
for arch in $tests; do
 for src in build/samples/*; do
  echo "$arch $src"
  args=(-v error -protocol_whitelist file,pipe -format_whitelist "$formats")
  arch -"$arch" "$bin/ffprobe" "${args[@]}" -select_streams a:0 -show_entries format=duration:stream=codec_type -of json -i "$src" | python3 -c 'import sys,json; d=json.load(sys.stdin); assert d["streams"] and float(d["format"]["duration"])>0'
  arch -"$arch" "$bin/ffmpeg" "${args[@]}" -nostdin -y -i "$src" -map 0:a:0 -vn -af aresample=async=1:first_pts=0 -ac 1 -ar 16000 -map_metadata -1 -c:a libmp3lame -b:a 48k build/check.mp3
  ffprobe -v error -show_entries stream=sample_rate,channels,codec_name -of csv=p=0 build/check.mp3 | grep -q '^mp3,16000,1'
  arch -"$arch" "$bin/ffmpeg" "${args[@]}" -nostdin -y -i "$src" -map 0:a:0 -vn -af aresample=async=1:first_pts=0 -ac 1 -ar 16000 -map_metadata -1 -c:a libmp3lame -b:a 48k -reservoir 0 -write_xing 0 -id3v2_version 0 build/check.mp3
  python3 -c 'raw=open("build/check.mp3","rb").read(); assert raw and len(raw)%216==0 and all(raw[i:i+3]==b"\xff\xf3\x68" and raw[i+4]==0 for i in range(0,len(raw),216))'
  arch -"$arch" "$bin/ffmpeg" -v error -protocol_whitelist pipe -f mp3 -i pipe:0 -ac 1 -ar 16000 -c:a pcm_s16le -f s16le pipe:1 < build/check.mp3 | python3 -c 'import os,sys; assert len(sys.stdin.buffer.read())==os.stat("build/check.mp3").st_size//216*1152'
  arch -"$arch" "$bin/ffmpeg" "${args[@]}" -nostdin -ss 0.20 -i "$src" -map 0:a:0 -vn -af aresample=async=1:first_pts=0 -ac 1 -ar 24000 -c:a pcm_s16le -f s16le pipe:1 | python3 -c 'import sys; raw=sys.stdin.buffer.read(); assert len(raw)>2400 and len(raw)%2==0 and any(raw)'
  ffprobe -v error -show_entries stream=sample_rate,channels,codec_name -of csv=p=0 build/check.mp3 | grep -q '^mp3,16000,1'
 done
done
