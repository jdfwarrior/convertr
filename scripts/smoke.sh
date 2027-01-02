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

stream_hash() {
  ffmpeg -nostdin -v error -i "$1" -map "0:$2" -c copy -f hash -hash sha256 -
}

ffmpeg -v error -f lavfi -i color=red:s=80x80 -frames:v 1 "$tmp/cover.png"
ffmpeg -v error -f lavfi -i testsrc2=s=320x180:d=3 -itsoffset 0.2 -f lavfi -i "sine=r=48000:d=2.8,aformat=channel_layouts=5.1" \
  -i "$tmp/en.srt" -i "$tmp/es.srt" -i "$tmp/tags" \
  -map 0:v -map 1:a -map 1:a -map 1:a -map 1:a -map 3 -map 2 -map 2 \
  -metadata:s:a:0 language=spa -metadata:s:a:1 language=eng -metadata:s:a:2 language=eng \
  -metadata:s:a:3 language=und -metadata:s:s:0 language=spa -metadata:s:s:1 language=eng \
  -metadata:s:s:2 language=eng -metadata:s:a:2 title=Commentary -metadata:s:s:2 title=SDH \
  -disposition:s:1 forced -disposition:s:2 default -attach "$tmp/cover.png" -metadata:s:t mimetype=image/png \
  -map_metadata 4 -map_chapters 4 -c:v libx264 -c:a ac3 -c:s srt "$input"
before=$(shasum "$input")
test "$(dist/convertr "$input" 2>"$tmp/log")" = "$output" || { cat "$tmp/log"; exit 1; }
grep -q 'copying compatible' "$tmp/log"
grep -q '100% complete.*elapsed.*original.*converted' "$tmp/log"
test "$(stream_hash "$input" v:0)" = "$(stream_hash "$output" v:0)"
test "$(stream_hash "$input" a:1)" = "$(stream_hash "$output" a:1)"
test "$(stream_hash "$input" v:1)" = "$(stream_hash "$output" v:1)"
ffmpeg -v error -copyts -i "$input" -map 0:s:1 "$tmp/before.srt"
ffmpeg -v error -copyts -i "$output" -map 0:s:0 "$tmp/after.srt"
cmp "$tmp/before.srt" "$tmp/after.srt"
test "$before" = "$(shasum "$input")"
ffprobe -v error -show_streams -show_format -show_chapters -of json "$output" > "$tmp/report"
ruby -rjson - "$tmp/report" "$output" <<'RUBY'
movie = JSON.parse(File.read(ARGV[0]))
tracks = movie.fetch("streams").group_by { |s| s["codec_type"] }
abort "video codec" unless tracks["video"].first["codec_name"] == "h264"
abort "audio" unless tracks["audio"].map { |a| [a["codec_name"], a["channels"]] } == [["aac",2],["ac3",6],["aac",2]]
abort "default audio" unless tracks["audio"].map { |a| a["disposition"]["default"] } == [1,0,0]
abort "subtitles" unless tracks["subtitle"].map { |s| s["codec_name"] } == ["mov_text","mov_text"]
abort "subtitle dispositions" unless tracks["subtitle"].map { |s| s["disposition"].values_at("default","forced") } == [[0,1],[1,0]]
abort "cover art" unless tracks["video"].last["disposition"]["attached_pic"] == 1
video = tracks["video"].first
tracks["audio"].each do |audio|
  offset = audio["start_time"].to_f - video["start_time"].to_f
  abort "A/V offset #{offset}" unless (offset - 0.2).abs < 0.035
  abort "A/V drift" unless (offset + audio["duration"].to_f - video["duration"].to_f).abs < 0.05
end
abort "audio title" unless tracks["audio"].last["tags"]["handler_name"] == "Commentary"
abort "subtitle title" unless tracks["subtitle"].last["tags"]["handler_name"] == "SDH"
abort "language" unless (tracks["audio"] + tracks["subtitle"]).all? { |s| s["tags"]["language"] == "eng" }
abort "chapters" unless movie["chapters"].map { |c| c["tags"]["title"] } == ["Opening","Closing"]
abort "chapter times" unless movie["chapters"].map { |c| c.values_at("start_time","end_time").map(&:to_f) } == [[0,1.5],[1.5,3]]
abort "metadata" unless movie["format"]["tags"].values_at("title","comment","date") == ["Feature","Keep this","2025"]
mp4 = File.binread(ARGV[1])
abort "fast start" unless mp4.index("moov") < mp4.index("mdat")
RUBY
before=$(shasum "$output")
if dist/convertr "$input" 2>/dev/null; then exit 1; fi
test "$before" = "$(shasum "$output")"

ffmpeg -v error -i "$input" -map 0:v -map 0:a:0 -map 0:a:3 -c:v copy -c:a aac -ac 2 "$tmp/untagged.mp4"
dist/convertr "$tmp/untagged.mp4" 2>"$tmp/log"
grep -q 'Keeping untagged audio' "$tmp/log"
ffprobe -v error -select_streams a -show_entries stream_tags=language -of csv=p=0 \
  "$tmp/untagged.converted.mp4" > "$tmp/languages"
test "$(cat "$tmp/languages")" = $'und\nund'

ffmpeg -v error -i "$input" -map 0:v -map 0:a:0 -c copy "$tmp/foreign.mkv"
if dist/convertr "$tmp/foreign.mkv" 2>"$tmp/log"; then exit 1; fi
grep -q 'no English or untagged audio' "$tmp/log"
test ! -e "$tmp/foreign.mp4"

# Exercise downscaling, the 60 fps ceiling and 7.1 to Dolby Digital 5.1.
ffmpeg -v error -f lavfi -i color=blue:s=2048x1152:r=120:d=0.5 \
  -f lavfi -i anullsrc=cl=7.1:r=48000:d=0.5 -c:v libx264 -preset ultrafast \
  -metadata:s:a language=eng -c:a flac "$tmp/large.mkv"
dist/convertr "$tmp/large.mkv" 2>"$tmp/log" || { cat "$tmp/log"; exit 1; }
grep -q 're-encoding' "$tmp/log"
ffprobe -v error -show_streams -of json "$tmp/large.mp4" | ruby -rjson -e '
  video, stereo, surround = JSON.parse(STDIN.read)["streams"]
  abort "video preset" unless video.values_at("codec_name","profile","level","pix_fmt","width","height") == ["h264","High",42,"yuv420p",1920,1080]
  abort "frame rate" unless video["avg_frame_rate"] == "60/1" && video["nb_frames"] == "30"
  abort "stereo" unless stereo.values_at("codec_name","channels") == ["aac",2]
  abort "surround" unless surround.values_at("codec_name","channels","bit_rate") == ["ac3",6,"640000"]
'

# Stable black bars, interlaced frames, and a non-integer source rate.
ffmpeg -v error -f lavfi -i "testsrc2=s=320x144:r=60000/1001:d=3,pad=320:180:0:18,tinterlace=mode=interleave_top" \
  -f lavfi -i anullsrc=d=3 -flags:v +ildct+ilme -c:v mpeg2video -c:a ac3 "$tmp/bars.mkv"
dist/convertr "$tmp/bars.mkv"
ffprobe -v error -show_streams -of json "$tmp/bars.mp4" | ruby -rjson -e '
  v = JSON.parse(STDIN.read)["streams"].first
  abort "crop, frame rate or deinterlacing" unless v.values_at("width","height","field_order","r_frame_rate") == [320,144,"progressive","30000/1001"]
'

# A real 10-bit PQ input exercises the built-in HDR to SDR conversion.
ffmpeg -v error -f lavfi -i "testsrc2=s=320x180:d=1,format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc" \
  -f lavfi -i anullsrc=d=1 \
  -c:v ffv1 -c:a flac "$tmp/hdr.mkv"
dist/convertr "$tmp/hdr.mkv"
ffprobe -v error -show_streams -of json "$tmp/hdr.mp4" | ruby -rjson -e '
  v = JSON.parse(STDIN.read)["streams"].first
  abort "HDR conversion" unless v.values_at("pix_fmt","color_transfer","color_primaries","color_space") == ["yuv420p","bt709","bt709","bt709"]
'

# An existing compatible AAC stereo track should survive without another lossy encode.
ffmpeg -v error -f lavfi -i testsrc2=s=160x90:d=5:r=24 \
  -f lavfi -i "anoisesrc=r=48000:d=5:seed=1234" -i "$tmp/en.srt" \
  -c:v libx264 -c:a aac -b:a 160k -ac 2 -metadata:s:a language=eng \
  -c:s mov_text -metadata:s:s language=eng "$tmp/ready.mp4"
dist/convertr "$tmp/ready.mp4"
test "$(stream_hash "$tmp/ready.mp4" a:0)" = "$(stream_hash "$tmp/ready.converted.mp4" a:0)"
test "$(stream_hash "$tmp/ready.mp4" s:0)" = "$(stream_hash "$tmp/ready.converted.mp4" s:0)"
