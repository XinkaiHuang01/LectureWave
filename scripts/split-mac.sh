#!/bin/bash
# Produce both single-architecture installers from the verified universal DMG.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(plutil -extract version raw mygo.json)
base="release/LectureWave-$version-macOS"
hdiutil verify "$base-Universal.dmg"
mnt=$(mktemp -d "$PWD/build/_source.XXXXXX")
hdiutil attach -readonly -nobrowse -mountpoint "$mnt" "$base-Universal.dmg"
trap 'hdiutil detach "$mnt"; rmdir "$mnt"' EXIT
src="$mnt/LectureWave.app"
codesign --verify --deep --strict "$src"
for arch in arm64 x86_64; do
 stage=$(mktemp -d "$PWD/build/_split-$arch.XXXXXX")
 app="$stage/LectureWave.app"
 ditto "$src" "$app"
 for input in "$src/Contents/Frameworks/"*.dylib "$src/Contents/Helpers/"{ffmpeg,ffprobe} "$src/Contents/MacOS/LectureWave"; do
  output="$app/${input#"$src/"}"
  lipo "$input" -thin "$arch" -output "$output"
  if [[ "$input" != */MacOS/LectureWave ]]; then codesign -fs - "$output"; fi
 done
 codesign -fs - "$app"
 codesign --verify --deep --strict "$app"
 dmg="$base-$arch.dmg"
 build/dmg-env/bin/dmgbuild -D "app=$app" -s scripts/dmg.py LectureWave "$dmg"
 hdiutil verify "$dmg"
done
