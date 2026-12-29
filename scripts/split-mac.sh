#!/bin/bash
# Produce both single-architecture installers from the verified universal DMG.
set -euo pipefail
cd "$(dirname "$0")/.."
base=release/LectureWave-1.0.5-macOS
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
 for path in Contents/MacOS/LectureWave Contents/Resources/bin/{ffmpeg,ffprobe}; do
  lipo "$src/$path" -thin "$arch" -output "$app/$path"
  if [[ "$path" == Contents/Resources/* ]]; then codesign -fs - "$app/$path"; fi
 done
 codesign -fs - "$app"
 codesign --verify --deep --strict "$app"
 dmg="$base-$arch.dmg"
 build/dmg-env/bin/dmgbuild -D "app=$app" -s scripts/dmg.py LectureWave "$dmg"
 hdiutil verify "$dmg"
done
