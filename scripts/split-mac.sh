#!/bin/bash
# Produce both single-architecture installers from the verified universal DMG.
set -euo pipefail
cd "$(dirname "$0")/.."
base=release/课声-1.0.3-macOS
hdiutil verify "$base-Universal.dmg"
mnt=$(mktemp -d "$PWD/build/source.XXXXXX")
hdiutil attach -readonly -nobrowse -mountpoint "$mnt" "$base-Universal.dmg"
trap 'hdiutil detach "$mnt"; rmdir "$mnt"' EXIT
src="$mnt/课声.app"
codesign --verify --deep --strict "$src"
for arch in arm64 x86_64; do
 stage=$(mktemp -d "$PWD/build/split-$arch.XXXXXX")
 app="$stage/课声.app"
 ditto "$src" "$app"
 for path in Contents/MacOS/课声 Contents/Resources/bin/{ffmpeg,ffprobe}; do
  lipo "$src/$path" -thin "$arch" -output "$app/$path"
  if [[ "$path" == Contents/Resources/* ]]; then codesign -fs - "$app/$path"; fi
 done
 codesign -fs - "$app"
 codesign --verify --deep --strict "$app"
 dmg="$base-$arch.dmg"
 build/dmg-env/bin/dmgbuild -D "app=$app" -s scripts/dmg.py 课声 "$dmg"
 hdiutil verify "$dmg"
done
