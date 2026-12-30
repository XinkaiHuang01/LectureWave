#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(plutil -extract version raw mygo.json)
export PATH="$PWD/build/deps/llvm-mingw-20261215-ucrt-macos-universal/bin:$PATH"
export NSISDIR="$PWD/build/deps/makensis/3.13/share/nsis"
mkdir -p build/windows/{bin,Licenses} release
media=build/deps/windows/shared
if [[ ! -f $media/ffprobe.exe || ! $media/ffmpeg.exe -nt scripts/media.sh || ! $media/ffmpeg.exe -nt scripts/media-sources.sh ]]; then
 bash scripts/media.sh windows
fi
cp "$media"/{ffmpeg,ffprobe}.exe build/windows/bin/
for lib in avcodec avfilter avformat avutil swresample; do
 name=$(readlink "$media/lib$lib/$lib.dll")
 x86_64-w64-mingw32-strip --strip-unneeded -o "build/windows/bin/$name" "$media/lib$lib/$name"
done
build/dmg-env/bin/python -c 'from PIL import Image; Image.open("resources/macos/AppIcon.icns").save("build/app.ico",format="ICO")'
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid version in mygo.json" >&2; exit 1; }
sed "s/@VERSION@/$version/g" scripts/windows.manifest > build/windows.manifest
sed "s/@VERSION@/$version/g; s/@VERSION_NUMBERS@/${version//./,}/g" scripts/windows.rc > build/windows.rc
x86_64-w64-mingw32-windres -i build/windows.rc -o app_windows_amd64.syso -O coff
trap 'rm -f app_windows_amd64.syso' EXIT
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -tags=mygo_nowebview -trimpath -ldflags='-s -w -H=windowsgui' -o build/windows/LectureWave.exe .
bash scripts/package-media.sh windows build/windows/Licenses build/windows/LectureWave.exe
for f in build/windows/{bin/*.dll,Licenses/*}; do
 dir=$(basename "$(dirname "$f")")
 printf 'Delete "$INSTDIR\\%s\\%s"\n' "$dir" "${f##*/}"
done >build/remove-files.nsh
build/deps/makensis/3.13/bin/makensis -INPUTCHARSET UTF8 -DAPP_VERSION="$version" scripts/windows.nsi
