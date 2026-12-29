#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
mkdir -p build/deps
cd build/deps
base=$PWD
fetch() {
  if ! test -f "$1"; then curl -fLSs --retry 3 "$2" -o "$1"; fi
  echo "$3  $1" | shasum -a 256 -c -
}
fetch ffmpeg.tar.xz https://ffmpeg.org/releases/ffmpeg-8.1.4.tar.xz 8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
fetch lame.tar.gz https://downloads.sourceforge.net/project/lame/lame/3.100/lame-3.100.tar.gz ddfe36cab873794038ae2c1210557ad34857a4b6bdc515785d1da9e175b1da1e
test -d ffmpeg-8.1.4 || tar xf ffmpeg.tar.xz
export PATH="$base/llvm-mingw-20261215-ucrt-macos-universal/bin:$PATH"
host=x86_64-w64-mingw32
prefix=$base/windows
mkdir -p "$prefix"
cd "$prefix"
export CC="$host-clang"
export AR="$host-ar" RANLIB="$host-ranlib" NM="$host-nm"
if ! test -f lib/libmp3lame.a; then
 tar xf ../lame.tar.gz
 (cd lame-3.100 && ./configure --build=arm-apple-darwin --host="$host" --disable-shared --enable-static --disable-frontend --disable-asm --prefix="$prefix" && make -j6 install)
fi
../ffmpeg-8.1.4/configure --arch=x86_64 --target-os=mingw32 --cross-prefix=$host- --enable-cross-compile --cc="$CC" --disable-x86asm --disable-autodetect --disable-doc --disable-debug --disable-network --disable-everything --enable-ffmpeg --enable-ffprobe --enable-libmp3lame --extra-cflags="-I./include" --extra-ldflags="-L./lib" --enable-protocol=file,pipe --enable-demuxer=mov,matroska,avi,mpegts,mp3,wav,aac,ogg,flac,asf,flv,mpegps,aiff --enable-parser=aac,aac_latm,ac3,mpegaudio,opus,vorbis,flac,dca,h264,hevc,mpegvideo --enable-decoder='aac*,ac3*,eac3,alac,mp1*,mp2*,mp3*,opus,vorbis,flac,pcm*,adpcm*,wmav*,wmapro,wmalossless,dca,amr*,speex,nellymoser,truehd' --enable-encoder=libmp3lame,pcm_s16le --enable-muxer=mp3,pcm_s16le --enable-filter=aresample,aformat,anull,atrim
printf '\noverride CFLAGS += -ffile-prefix-map=%s=.\n' "$base" >> ffbuild/config.mak
make -j8 ffmpeg.exe ffprobe.exe
