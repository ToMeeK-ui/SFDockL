#!/bin/sh
# SPDX-License-Identifier: MIT
#
# Baut ffmpeg und ffprobe klein und statisch: nur, was der Player von SFDockL braucht (LGPL, ohne GPL-Teile).
# Aufruf im leeren Bauordner:  ZIG=/pfad/zig sh build.sh <Quelle> <amd64|arm64|windows> <Zielordner>
# Zig dient nur als C-Compiler: Er bringt Clang, Linker und musl für alle Ziele mit.
set -eu

src=$1 target=$2 out=$3
zig=${ZIG:-zig}

case $target in
    amd64)   triple=x86_64-linux-musl  arch=x86_64  os=linux ;;
    arm64)   triple=aarch64-linux-musl arch=aarch64 os=linux ;;
    windows) triple=x86_64-windows-gnu arch=x86_64  os=mingw32 ;; # nur zum Testen
    *) echo "unknown target: $target" >&2; exit 1 ;;
esac

# musl gibt Threads sonst nur 128 KB Stack, das reicht ffmpeg nicht.
ldflags="-s -Wl,--gc-sections"
[ $os = linux ] && ldflags="$ldflags -static -Wl,-z,stack-size=2097152"

# Container wie in der Liste "formats" in backend/internal/play/play.go
demuxers=matroska,mov,avi,mpegts,asf
# Ton, der in Filmen vorkommt
decoders=aac,aac_latm,ac3,eac3,dca,truehd,mlp,flac,alac,mp3float,mp2float,mp1float,opus,vorbis
decoders=$decoders,wmav1,wmav2,wmapro,wmalossless,adpcm_ms,adpcm_ima_wav
decoders=$decoders,pcm_s16le,pcm_s16be,pcm_s24le,pcm_s24be,pcm_s32le,pcm_s32be,pcm_u8,pcm_f32le,pcm_f64le
decoders=$decoders,pcm_alaw,pcm_mulaw,pcm_bluray,pcm_dvd
# Bild wird nur kopiert. Ohne diese Dekoder kennt ffmpeg aber die Reihenfolge der B-Bilder nicht (falsche
# Zeitstempel) und bei VP9 nicht das Farbformat (kein MP4). Bei den übrigen Formaten reichen die Parser.
decoders=$decoders,h264,hevc,vp9
parsers=h264,hevc,av1,vp8,vp9,mpegvideo,mpeg4video,vc1
parsers=$parsers,aac,aac_latm,ac3,dca,mlp,flac,mpegaudio,opus,vorbis

"$src/configure" \
    --enable-cross-compile --arch=$arch --target-os=$os \
    --cc="$zig cc -target $triple" --host-cc="$zig cc" \
    --ar="$zig ar" --ranlib="$zig ranlib" --nm=true --disable-stripping \
    --extra-cflags="-fno-sanitize=all -ffunction-sections -fdata-sections" --extra-ldflags="$ldflags" \
    --disable-autodetect --disable-everything --disable-doc --disable-debug \
    --disable-network --disable-avdevice --disable-swscale --disable-ffplay \
    --enable-demuxer=$demuxers --enable-decoder=$decoders --enable-parser=$parsers \
    --enable-bsf=extract_extradata --enable-encoder=aac --enable-muxer=mp4 \
    --enable-protocol=fd,pipe,concat,subfile,file --enable-filter=aresample,aformat,anull \
    || { tail -n 40 ffbuild/config.log >&2; exit 1; }

[ $os = mingw32 ] && exe=.exe || exe=
make -j"${JOBS:-$(nproc)}" ffmpeg$exe ffprobe$exe
mkdir -p "$out"
cp ffmpeg$exe ffprobe$exe "$out/"
