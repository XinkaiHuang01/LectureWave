#!/bin/bash
# Build ffmpeg and ffprobe against a single set of audio libraries.
set -euo pipefail
cd "$(dirname "$0")/.."
bash scripts/media-sources.sh
cd build/deps
base=$PWD
arch=$1
case "$arch" in
 arm64|x86_64)
  export MACOSX_DEPLOYMENT_TARGET=13.0 CC="clang -arch $arch"
  cpu=$arch
  host=x86_64-apple-darwin
  if [[ $arch == arm64 ]]; then cpu=aarch64; host=arm-apple-darwin; fi
  platform=(--arch="$cpu" --target-os=darwin --install-name-dir=@rpath
            --extra-ldexeflags=-Wl,-rpath,@executable_path/../Frameworks
            --extra-ldflags="-L../lib -Wl,-dead_strip")
  suffix=;;
 windows)
  export PATH="$base/llvm-mingw-20261215-ucrt-macos-universal/bin:$PATH"
  host=x86_64-w64-mingw32
  export CC="$host-clang" AR="$host-ar" RANLIB="$host-ranlib" NM="$host-nm"
  platform=(--arch=x86_64 --target-os=mingw32 --cross-prefix="$host-" --extra-ldflags=-L../lib)
  suffix=.exe;;
 *) echo "Usage: $0 arm64|x86_64|windows" >&2; exit 2;;
esac
prefix=$base/$arch
mkdir -p "$prefix/shared"
cd "$prefix"
if ! test -f lib/libmp3lame.a; then
 tar xf ../lame.tar.gz
 (cd lame-3.100 && ./configure --build=arm-apple-darwin --host="$host" --disable-shared --enable-static --disable-frontend --prefix="$prefix" && make -j6 install)
fi
# Keep old static archives out of the linker's search path on incremental builds.
cd shared
../../ffmpeg-8.1.4/configure "${platform[@]}" --cc="$CC" --enable-cross-compile \
 --disable-x86asm --disable-autodetect --disable-doc --disable-debug --disable-network \
 --disable-everything --disable-avdevice --disable-swscale --enable-small \
 --enable-shared --disable-static --enable-ffmpeg --enable-ffprobe \
 --enable-libmp3lame --extra-cflags=-I../include --enable-protocol=file,pipe \
 --enable-demuxer=mov,matroska,avi,mpegts,mp3,wav,aac,ogg,flac,asf,flv,mpegps,aiff \
 --enable-parser=aac,aac_latm,ac3,mpegaudio,opus,vorbis,flac,dca,h264,hevc,mpegvideo \
 --enable-decoder='aac*,ac3*,eac3,alac,mp1*,mp2*,mp3*,opus,vorbis,flac,pcm*,adpcm*,wmav*,wmapro,wmalossless,dca,amr*,speex,nellymoser,truehd' \
 --enable-encoder=libmp3lame,pcm_s16le --enable-muxer=mp3,pcm_s16le \
 --enable-filter=aresample,aformat,anull,atrim
printf '\noverride CFLAGS += -ffile-prefix-map=%s=.\n' "$base" >> ffbuild/config.mak
make -j6 "ffmpeg$suffix" "ffprobe$suffix"
