#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PWD/build/deps/llvm-mingw-20261215-ucrt-macos-universal/bin:$PATH"
export NSISDIR="$PWD/build/deps/makensis/3.13/share/nsis"
mkdir -p build/windows/{bin,Licenses} release
if [[ ! -f build/deps/windows/ffprobe.exe || ! build/deps/windows/ffmpeg.exe -nt scripts/media-windows.sh ]]; then
 bash scripts/media-windows.sh
fi
cp build/deps/windows/{ffmpeg,ffprobe}.exe build/windows/bin/
cp THIRD_PARTY_NOTICES.txt build/deps/{ffmpeg.tar.xz,lame.tar.gz,ffmpeg-8.1.4/COPYING.LGPLv2.1} scripts/media-windows.sh build/windows/Licenses/
cp build/deps/windows/lame-3.100/COPYING build/windows/Licenses/LAME.txt
echo 'FFmpeg 8.1.4 (https://ffmpeg.org) with LAME 3.100 (https://lame.sourceforge.io) under LGPL. Sources included. On macOS put media-windows.sh in scripts/, archives and extracted LLVM-MinGW 20261215 in build/deps/, then run bash scripts/media-windows.sh.' >build/windows/Licenses/Media.txt
for f in build/windows/Licenses/*;do echo 'Delete "$INSTDIR\Licenses\'"${f##*/}"'"';done >build/remove-licenses.nsh
build/dmg-env/bin/python -c 'from PIL import Image; Image.open("resources/macos/AppIcon.icns").save("build/app.ico",format="ICO")'
x86_64-w64-mingw32-windres -i scripts/windows.rc -o app_windows_amd64.syso -O coff
trap 'rm -f app_windows_amd64.syso' EXIT
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -tags=mygo_nowebview -trimpath -ldflags='-s -w -H=windowsgui' -o build/windows/LectureWave.exe .
build/deps/makensis/3.13/bin/makensis -INPUTCHARSET UTF8 scripts/windows.nsi
