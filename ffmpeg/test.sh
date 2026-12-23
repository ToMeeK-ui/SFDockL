#!/bin/sh
# SPDX-License-Identifier: MIT
#
# Selbsttest für den Build im Image: Angaben lesen und Ton umwandeln, mit denselben Schaltern wie der Player.
# Aufruf: sh test.sh <Ordner mit ffmpeg und ffprobe>
set -eu
bin=$1 dir=$(dirname "$0")
only="-protocol_whitelist fd,pipe -format_whitelist matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mpegts,asf -fd 0 -i fd:"

probe() { "$bin/ffprobe" -v error -print_format csv=p=0 -show_entries stream=codec_name,profile,level,width,height,channels $only; }

got=$(probe <"$dir/test.mkv" | tr '\n' ' ' | tr -d '\r')
want="h264,High,10,64,64 ac3,unknown,-99,1 "
[ "$got" = "$want" ] || { echo "ffprobe: got '$got', want '$want'" >&2; exit 1; }

out=$(mktemp)
"$bin/ffmpeg" -v error -threads 2 $only -map 0:0 -c:v copy -map 0:1 -c:a aac -ac 2 -b:a 192k \
    -movflags frag_keyframe+empty_moov+default_base_moof -f mp4 pipe:1 <"$dir/test.mkv" >"$out"
got=$(probe <"$out" | tr '\n' ' ' | tr -d '\r')
# Zeitstempel des Bilds: falsch, wenn der Bild-Dekoder fehlt (Reihenfolge der B-Bilder unbekannt)
pts=$("$bin/ffprobe" -v error -select_streams 0 -show_entries packet=pts,dts -print_format csv=p=0 $only <"$out" | head -n 4 | tr '\n' ' ' | tr -d '\r')
rm -f "$out"
want="h264,High,10,64,64 aac,LC,-99,2 "
[ "$got" = "$want" ] || { echo "ffmpeg: got '$got', want '$want'" >&2; exit 1; }
want="1280,0 3200,640 1920,1280 2560,1920 "
[ "$pts" = "$want" ] || { echo "ffmpeg: timestamps '$pts', want '$want'" >&2; exit 1; }
echo "ffmpeg ok"
