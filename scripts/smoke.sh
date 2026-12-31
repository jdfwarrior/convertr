#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
input="$tmp/My movie.mkv"
output="$tmp/My movie.mp4"
printf '1\n00:00:00,100 --> 00:00:01,200\nHello\n' > "$tmp/en.srt"
sed 's/Hello/Hola/' "$tmp/en.srt" > "$tmp/es.srt"
cat > "$tmp/tags" <<'TAGS'
;FFMETADATA1
title=Feature
comment=Keep this
date=2025
[CHAPTER]
TIMEBASE=1/1000
START=0
END=1500
title=Opening
[CHAPTER]
TIMEBASE=1/1000
START=1500
END=3000
title=Closing
TAGS

ffmpeg -v error -f lavfi -i testsrc2=s=320x180:d=3 -f lavfi -i anullsrc=cl=5.1:r=48000:d=3 \
  -i "$tmp/en.srt" -i "$tmp/es.srt" -i "$tmp/tags" \
  -map 0:v -map 1:a -map 1:a -map 1:a -map 1:a -map 3 -map 2 -map 2 \
  -metadata:s:a:0 language=spa -metadata:s:a:1 language=eng -metadata:s:a:2 language=eng \
  -metadata:s:a:3 language=und -metadata:s:s:0 language=spa -metadata:s:s:1 language=eng \
  -metadata:s:s:2 language=eng -metadata:s:a:2 title=Commentary -metadata:s:s:2 title=SDH \
  -map_metadata 4 -map_chapters 4 -c:v mpeg4 -c:a ac3 -c:s srt "$input"
before=$(shasum "$input")
test "$(dist/convertr "$input")" = "$output"
test "$before" = "$(shasum "$input")"
ffprobe -v error -show_streams -show_format -show_chapters -of json "$output" > "$tmp/report"
ruby -rjson - "$tmp/report" "$output" <<'RUBY'
movie = JSON.parse(File.read(ARGV[0]))
tracks = movie.fetch("streams").group_by { |s| s["codec_type"] }
abort "video codec" unless tracks["video"].first["codec_name"] == "h264"
abort "audio" unless tracks["audio"].map { |a| [a["codec_name"], a["channels"]] } == [["aac",2],["ac3",6],["aac",2]]
abort "subtitles" unless tracks["subtitle"].size == 2
abort "audio title" unless tracks["audio"].last["tags"]["handler_name"] == "Commentary"
abort "subtitle title" unless tracks["subtitle"].last["tags"]["handler_name"] == "SDH"
abort "language" unless (tracks["audio"] + tracks["subtitle"]).all? { |s| s["tags"]["language"] == "eng" }
abort "chapters" unless movie["chapters"].map { |c| c["tags"]["title"] } == ["Opening","Closing"]
abort "metadata" unless movie["format"]["tags"].values_at("title","comment","date") == ["Feature","Keep this","2025"]
mp4 = File.binread(ARGV[1])
abort "fast start" unless mp4.index("moov") < mp4.index("mdat")
RUBY
if dist/convertr "$input" 2>/dev/null; then exit 1; fi

ffmpeg -v error -i "$input" -map 0:v -map 0:a:0 -map 0:a:3 -c:v copy -c:a aac -ac 2 "$tmp/untagged.mp4"
dist/convertr "$tmp/untagged.mp4"
ffprobe -v error -select_streams a -show_entries stream_tags=language -of csv=p=0 \
  "$tmp/untagged.converted.mp4" > "$tmp/languages"
test "$(cat "$tmp/languages")" = $'und\nund'

ffmpeg -v error -i "$input" -map 0:v -map 0:a:0 -c copy "$tmp/foreign.mkv"
if dist/convertr "$tmp/foreign.mkv" 2>"$tmp/log"; then exit 1; fi
grep -q 'no English or untagged audio' "$tmp/log"
test ! -e "$tmp/foreign.mp4"
