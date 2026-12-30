#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(plutil -extract version raw mygo.json)
export MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1
# Use the macOS SDK even when a separate SQLite is installed by Homebrew.
sdk=$(xcrun --sdk macosx --show-sdk-path)
export CGO_CFLAGS="-mmacosx-version-min=13.0 -I$sdk/usr/include"
export CGO_LDFLAGS="-mmacosx-version-min=13.0 -L$sdk/usr/lib"
app=build/universal/LectureWave.app
contents=$app/Contents
res=$contents/Resources
mkdir -p "$contents"/{MacOS,Helpers,Frameworks} "$res/Licenses" release
cp resources/macos/Info.plist "$contents/"
# Retire files from the previous bundle layout on incremental builds.
rm -f "$res/icon.png" "$res/bin/"{ffmpeg,ffprobe}
rmdir "$res/bin" 2>/dev/null || true
cp resources/macos/AppIcon.icns resources/{dawn,nocturne}.png "$res/"
plutil -replace LSMinimumSystemVersion -string 13.0 "$contents/Info.plist"
for key in CFBundleShortVersionString CFBundleVersion; do
 plutil -insert "$key" -string "$version" "$contents/Info.plist"
done
for arch in arm64 x86_64; do
 goarch=$arch
 if [[ $arch == x86_64 ]]; then goarch=amd64; fi
 GOARCH=$goarch CC="clang -arch $arch" go build -tags=lecturewave_bundle,libsqlite3,sqlite_omit_load_extension -trimpath -ldflags='-s -w' -o build/main-$goarch .
 otool -L "build/main-$goarch" | grep -F '/usr/lib/libsqlite3.dylib'
 media=build/deps/$arch/shared
 if [[ ! -x $media/ffprobe || ! $media/ffmpeg -nt scripts/media.sh || ! $media/ffmpeg -nt scripts/media-sources.sh ]]; then
  bash scripts/media.sh "$arch"
 fi
done
lipo -create build/main-{arm64,amd64} -output "$contents/MacOS/LectureWave"
for lib in avcodec avfilter avformat avutil swresample; do
 name=$(readlink "build/deps/arm64/shared/lib$lib/lib$lib.dylib")
 dylib="$contents/Frameworks/$name"
 lipo -create build/deps/{arm64,x86_64}/shared/"lib$lib/$name" -output "$dylib"
 strip -x "$dylib"
 codesign -fs - "$dylib"
done
for tool in ffmpeg ffprobe; do
 lipo -create build/deps/{arm64,x86_64}/shared/"$tool" -output "$contents/Helpers/$tool"
 codesign -fs - "$contents/Helpers/$tool"
done
bash scripts/package-media.sh arm64 "$res/Licenses" build/main-{arm64,amd64}
codesign -fs - "$app"
codesign --verify --deep --strict "$app"
for exe in "$contents/MacOS/LectureWave" "$contents/Helpers/"* "$contents/Frameworks/"*.dylib; do
 test "$(lipo -archs "$exe")" = "x86_64 arm64"
 otool -arch all -l "$exe" | awk '/minos/{print FILENAME,$0; n++; if ($2!=13) exit 1} END{if(n!=2) exit 1}'
done
dmg="release/LectureWave-$version-macOS-Universal.dmg"
build/dmg-env/bin/dmgbuild -s scripts/dmg.py LectureWave "$dmg"
hdiutil verify "$dmg"
