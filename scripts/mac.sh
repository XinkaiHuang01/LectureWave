#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1
app=build/universal/LectureWave.app
res=$app/Contents/Resources
mkdir -p "$app/Contents/MacOS" "$res/bin" "$res/Licenses" release
cp resources/macos/Info.plist "$app/Contents/"
cp resources/macos/AppIcon.icns resources/icon.png "$res/"
plutil -replace LSMinimumSystemVersion -string 13.0 "$app/Contents/Info.plist"
for key in CFBundleShortVersionString CFBundleVersion; do
 plutil -replace "$key" -string 1.0.5 "$app/Contents/Info.plist"
done
for arch in arm64 x86_64; do
 goarch=$arch
 if [[ $arch == x86_64 ]]; then goarch=amd64; fi
 GOARCH=$goarch CC="clang -arch $arch" go build -trimpath -ldflags='-s -w' -o build/main-$goarch .
 if [[ ! -x build/deps/$arch/ffprobe || ! build/deps/$arch/ffmpeg -nt scripts/media.sh ]]; then
  bash scripts/media.sh "$arch"
 fi
done
lipo -create build/main-{arm64,amd64} -output "$app/Contents/MacOS/LectureWave"
for tool in ffmpeg ffprobe; do
 lipo -create build/deps/{arm64,x86_64}/"$tool" -output "$res/bin/$tool"
 codesign -fs - "$res/bin/$tool"
done
cp THIRD_PARTY_NOTICES.txt build/deps/{ffmpeg.tar.xz,lame.tar.gz,ffmpeg-8.1.4/COPYING.LGPLv2.1} scripts/media.sh "$res/Licenses/"
cp build/deps/arm64/lame-3.100/COPYING "$res/Licenses/LAME.txt"
echo 'FFmpeg 8.1.4 (https://ffmpeg.org) with LAME 3.100 (https://lame.sourceforge.io) under LGPL. Unmodified source archives included. To rebuild, copy media.sh into scripts/ and archives into build/deps/, then run bash scripts/media.sh arm64 or bash scripts/media.sh x86_64.' > "$res/Licenses/Media.txt"
codesign -fs - "$app"
codesign --verify --deep --strict "$app"
for exe in "$app/Contents/MacOS/LectureWave" "$res/bin/"*; do
 test "$(lipo -archs "$exe")" = "x86_64 arm64"
 otool -arch all -l "$exe" | awk '/minos/{print FILENAME,$0; n++; if ($2!=13) exit 1} END{if(n!=2) exit 1}'
done
dmg=release/LectureWave-1.0.5-macOS-Universal.dmg
build/dmg-env/bin/dmgbuild -s scripts/dmg.py LectureWave "$dmg"
hdiutil verify "$dmg"
