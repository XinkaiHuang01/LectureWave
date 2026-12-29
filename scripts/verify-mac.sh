#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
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
hdiutil attach -readonly -nobrowse -mountpoint "$mnt" "release/LectureWave-1.0.5-macOS-$variant.dmg"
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
 test "$(plutil -extract "$key" raw "$app/Contents/Info.plist")" = 1.0.5
done
codesign --verify --deep --strict "$app"
for exe in "$app/Contents/MacOS/LectureWave" "$app/Contents/Resources/bin/"{ffmpeg,ffprobe}; do
 test "$(lipo -archs "$exe")" = "$expected"
 codesign --verify --strict "$exe"
 otool -arch all -l "$exe" | awk '/minos/{n++; if ($2!=13) exit 1} END{if(!n) exit 1}'
done
if [[ $scope == --static-only ]]; then
 echo "$variant package validated. Static checks only, no media tools executed."
 exit 0
fi
bin=$(mktemp -d "$PWD/build/_check-tools.XXXXXX")
cp "$app/Contents/Resources/bin/"{ffmpeg,ffprobe} "$bin/"
trap 'rm -f "$bin/ffmpeg" "$bin/ffprobe"; rmdir "$bin"; hdiutil detach "$mnt"; rmdir "$mnt"' EXIT
formats=$(sed -n 's/^const demuxers = "\(.*\)"/\1/p' jobs.go)
mkdir -p build/samples
for ext in mp4 mov m4v mkv webm avi flv ts mts m2ts mpg mpeg wmv mp3 wav m4a aac flac ogg opus wma; do
 opts=(-vn -ar 48000)
 case "$ext" in
 flv) opts=(-ar 44100);;
 mts|m2ts) opts=(-f mpegts -c:a aac);;
 m4v) opts=(-f mp4 -c:a aac);;
 esac
 ffmpeg -v error -y -i qa/synthetic.m4a -t 1 "${opts[@]}" "build/samples/课堂 回放.$ext"
done
for arch in $tests; do
 for src in build/samples/*; do
  echo "$arch $src"
  args=(-v error -protocol_whitelist file,pipe -format_whitelist "$formats")
  arch -"$arch" "$bin/ffprobe" "${args[@]}" -select_streams a:0 -show_entries format=duration:stream=codec_type -of json -i "$src" | python3 -c 'import sys,json; d=json.load(sys.stdin); assert d["streams"] and float(d["format"]["duration"])>0'
  arch -"$arch" "$bin/ffmpeg" "${args[@]}" -nostdin -y -i "$src" -map 0:a:0 -vn -af aresample=async=1:first_pts=0 -ac 1 -ar 16000 -c:a libmp3lame -b:a 48k build/check.mp3
  arch -"$arch" "$bin/ffmpeg" "${args[@]}" -nostdin -ss 0.20 -i "$src" -map 0:a:0 -vn -af aresample=async=1:first_pts=0 -ac 1 -ar 24000 -c:a pcm_s16le -f s16le pipe:1 | python3 -c 'import sys; raw=sys.stdin.buffer.read(); assert len(raw)>2400 and len(raw)%2==0 and any(raw)'
  ffprobe -v error -show_entries stream=sample_rate,channels,codec_name -of csv=p=0 build/check.mp3 | grep -q '^mp3,16000,1'
 done
done
