#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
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
x86_64-w64-mingw32-windres -i scripts/windows.rc -o app_windows_amd64.syso -O coff
trap 'rm -f app_windows_amd64.syso' EXIT
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -tags=mygo_nowebview -trimpath -ldflags='-s -w -H=windowsgui' -o build/windows/LectureWave.exe .
bash scripts/package-media.sh windows build/windows/Licenses build/windows/LectureWave.exe
for f in build/windows/{bin/*.dll,Licenses/*}; do
 dir=$(basename "$(dirname "$f")")
 printf 'Delete "$INSTDIR\\%s\\%s"\n' "$dir" "${f##*/}"
done >build/remove-files.nsh
build/deps/makensis/3.13/bin/makensis -INPUTCHARSET UTF8 scripts/windows.nsi
