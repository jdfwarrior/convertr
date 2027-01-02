package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOutputPath(t *testing.T) {
	for input, want := range map[string]string{
		"Feature Film.mkv": "Feature Film.mp4",
		"/a/b.c.mp4":       "/a/b.c.converted.mp4",
		"a.MP4":            "a.converted.mp4",
		"a":                "a.mp4",
		".hidden":          ".hidden.mp4",
	} {
		if got := outputPath(input); got != want {
			t.Errorf("outputPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRejectBadInputAndExistingOutput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "file.mkv")
	output := outputPath(input)
	for _, name := range []string{input, output} {
		if err := os.WriteFile(name, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{nil, {input, input}, {dir}, {input}, {input + ".missing"}} {
		if err := run(context.Background(), args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != "existing" {
		t.Fatal("output changed")
	}
}

func checkOption(t *testing.T, args []string, option, want string) {
	t.Helper()
	i := slices.Index(args, option)
	if i < 0 || i+1 >= len(args) || args[i+1] != want {
		t.Errorf("expected %s %s in %q", option, want, args)
	}
}

func compatibleVideo() stream {
	return stream{Kind: "video", Codec: "h264", Profile: "High", Level: 42, PixelFormat: "yuv420p", Width: 1920, Height: 1080, FieldOrder: "progressive", FrameRate: "60/1", AverageRate: "60000/1001"}
}

func TestVideoCopy(t *testing.T) {
	for _, profile := range []string{"Constrained Baseline", "Baseline", "Main", "High"} {
		video := compatibleVideo()
		video.Profile = profile
		if reason := video.encodeReason(); reason != "" {
			t.Fatal(profile, reason)
		}
		if args := video.videoArgs(""); !slices.Equal(args, []string{"-c:v:0", "copy"}) {
			t.Fatal(args)
		}
	}
}

func TestVideoEncode(t *testing.T) {
	for name, change := range map[string]func(*stream){
		"codec":         func(v *stream) { v.Codec = "hevc" },
		"profile":       func(v *stream) { v.Profile = "High 10" },
		"level":         func(v *stream) { v.Level = 50 },
		"unknown level": func(v *stream) { v.Level = -99 },
		"dimensions":    func(v *stream) { v.Width = 1922 },
		"height":        func(v *stream) { v.Height = 1082 },
		"nominal":       func(v *stream) { v.FrameRate = "60001/1000" },
		"average":       func(v *stream) { v.AverageRate = "120/1" },
		"unknown fps":   func(v *stream) { v.FrameRate = "0/0"; v.AverageRate = "N/A" },
		"bit depth":     func(v *stream) { v.BitDepth = "10" },
		"format":        func(v *stream) { v.PixelFormat = "yuv420p10le" },
		"interlaced":    func(v *stream) { v.FieldOrder = "tt" },
		"unknown scan":  func(v *stream) { v.FieldOrder = "" },
		"PQ":            func(v *stream) { v.Transfer = "smpte2084" },
		"HLG":           func(v *stream) { v.Transfer = "arib-std-b67" },
		"bitrate":       func(v *stream) { v.BitRate = "70000000" },
	} {
		t.Run(name, func(t *testing.T) {
			v := compatibleVideo()
			change(&v)
			if v.encodeReason() == "" {
				t.Fatal("would copy incompatible video")
			}
			args := v.videoArgs("")
			for opt, want := range map[string]string{"-c:v:0": "libx264", "-preset:v:0": "medium", "-crf:v:0": "22", "-profile:v:0": "high", "-level:v:0": "4.2"} {
				checkOption(t, args, opt, want)
			}
			filter := args[slices.Index(args, "-filter:v:0")+1]
			if strings.Contains(filter, "bwdif") != (v.FieldOrder != "progressive") ||
				strings.Contains(filter, "intent=perceptual") != v.hdr() ||
				strings.Contains(filter, "fps=60") != (name == "nominal" || name == "average" || name == "unknown fps") {
				t.Error(filter)
			}
		})
	}
}

func track(index int, kind, codec, lang string) stream {
	st := stream{Index: index, Kind: kind, Codec: codec}
	st.Tags.Language = lang
	return st
}

func TestSelection(t *testing.T) {
	cover := track(1, "video", "mjpeg", "")
	cover.Disposition.Attached = 1
	main := track(4, "audio", "ac3", "eng")
	main.SampleRate = "48000"
	main.Channels = 6
	comment := track(5, "audio", "aac", "en-US")
	comment.Tags.Handler = "Commentary"
	comment.Profile, comment.Channels, comment.SampleRate = "LC", 2, "44100"
	sub := track(7, "subtitle", "ass", "ENG")
	sub.Tags.Title = "Signs"
	sub.Disposition.Forced = 1
	s, err := selectTracks(probe{Streams: []stream{cover, compatibleVideo(), track(2, "audio", "ac3", "spa"), track(3, "audio", "aac", "und"), main, comment,
		track(6, "subtitle", "subrip", "spa"), sub, track(8, "subtitle", "mov_text", "eng"), track(9, "subtitle", "dvd_subtitle", "eng"), track(10, "subtitle", "hdmv_pgs_subtitle", "eng")}})
	if err != nil || s.untagged || len(s.skipped) != 2 {
		t.Fatal(s, err)
	}
	args := s.args("input", "output", "matroska,webm", "", io.Discard)
	var maps []string
	for i, key := range args {
		if key == "-map" {
			maps = append(maps, args[i+1])
		}
	}
	if strings.Join(maps, ",") != "0:0,0:4,0:4,0:5,0:7,0:8,0:1" {
		t.Fatal(maps)
	}
	for key, want := range map[string]string{
		"-c:a:0": "aac", "-ac:a:0": "2", "-b:a:0": "160k", "-c:a:1": "copy", "-c:a:2": "copy",
		"-disposition:a:0": "+default", "-disposition:a:1": "-default", "-disposition:a:2": "-default",
		"-c:s:0": "mov_text", "-disposition:s:0": "forced", "-c:s:1": "copy", "-disposition:s:1": "0",
		"-disposition:v:1": "attached_pic", "-map_chapters": "0", "-map_metadata": "0", "-movflags": "+faststart", "-movie_timescale": "1000",
	} {
		checkOption(t, args, key, want)
	}
	for _, value := range []string{"handler_name=Commentary", "handler_name=Signs", "-copyts", "-n"} {
		if !slices.Contains(args, value) {
			t.Error(value)
		}
	}
}

func TestUntaggedFallback(t *testing.T) {
	video := compatibleVideo()
	foreign := track(1, "audio", "aac", "deu")
	multi := track(2, "audio", "eac3", "und")
	multi.Channels = 8
	s, err := selectTracks(probe{Streams: []stream{video, foreign, multi, track(3, "audio", "flac", "")}})
	if err != nil || !s.untagged || len(s.audio) != 2 || s.audio[0].Index != 2 {
		t.Fatal(s, err)
	}
	args := s.audioArgs(io.Discard)
	checkOption(t, args, "-c:a:1", "ac3")
	checkOption(t, args, "-b:a:1", "640k")
	checkOption(t, args, "-ac:a:1", "6")
	checkOption(t, args, "-c:a:2", "aac")
	for _, streams := range [][]stream{nil, {video}, {foreign}, {video, foreign}, {multi}} {
		if _, err := selectTracks(probe{Streams: streams}); err == nil {
			t.Error("accepted invalid source", streams)
		}
	}
}

func TestAACCopy(t *testing.T) {
	a := stream{Codec: "aac", Profile: "LC", Channels: 2, BitRate: "159936", SampleRate: "48000"}
	if a.audioCodec(false, true) != "copy" {
		t.Fatal("unnecessary AAC encode")
	}
	a.BitRate = "96000"
	if a.audioCodec(false, true) != "aac" || a.audioCodec(false, false) != "copy" {
		t.Fatal("wrong bitrate policy")
	}
	a.Channels = 6
	if a.audioCodec(false, false) != "aac" {
		t.Fatal("missing downmix")
	}
}

func TestCrop(t *testing.T) {
	sample := "lavfi.cropdetect.w=1920\nlavfi.cropdetect.h=800\nlavfi.cropdetect.x=0\nlavfi.cropdetect.y=140\n"
	if cropSample(sample, 1920, 1080) != "1920:800:0:140" || cropSample(sample, 1920, 1000) != "" || cropSample("", 1920, 1080) != "" {
		t.Fatal("incorrect crop")
	}
}

func TestProgress(t *testing.T) {
	if got := progress(25, 100, 5, 5*time.Second); got != "25.0%  5.00x  ETA 15s  elapsed 5s" {
		t.Error(got)
	}
	if got := progress(25, 0, 0, 5*time.Second); !strings.Contains(got, "ETA pending") {
		t.Error(got)
	}
}

func TestFailureCleanup(t *testing.T) {
	for _, mode := range []string{"probe", "encode", "cancel", "race"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			input := filepath.Join(dir, "test.mkv")
			output := outputPath(input)
			write := func(file, content string) {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("test.mkv", "original")
			t.Setenv("PATH", dir)
			t.Setenv("OUTPUT", output)
			t.Setenv("MODE", mode)
			write("ffprobe", `#!/bin/sh
if [ "$MODE" = probe ]; then echo '{'; exit 0; fi
echo '{"streams":[{"codec_type":"video","codec_name":"h264","profile":"High","level":40,"width":640,"height":480,"field_order":"progressive","r_frame_rate":"24/1","pix_fmt":"yuv420p"},{"index":1,"codec_type":"audio"}]}'
`)
			write("ffmpeg", `#!/bin/sh
for last do :; done
printf 'partial' > "$last"
case "$MODE" in
  race) printf 'competing' > "$OUTPUT";;
  cancel) exec /bin/sleep 30;;
  *) exit 1;;
esac
`)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if mode == "cancel" {
				go func() {
					for ctx.Err() == nil {
						if files, _ := filepath.Glob(filepath.Join(dir, ".convertr-*", "finished.mp4")); len(files) > 0 {
							cancel()
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
			err := run(ctx, []string{input})
			if err == nil {
				t.Fatal("expected failure")
			}
			if mode == "cancel" && err.Error() != "conversion canceled" {
				t.Error(err)
			}
			if files, _ := filepath.Glob(filepath.Join(dir, ".convertr-*")); len(files) > 0 {
				t.Fatal(files)
			}
			data, err := os.ReadFile(output)
			if mode == "race" {
				if string(data) != "competing" {
					t.Fatal("overwrote competing file")
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published output on failure")
			}
			if data, _ := os.ReadFile(input); string(data) != "original" {
				t.Fatal("modified source")
			}
		})
	}
}

func TestDependencyChecks(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	input := filepath.Join(dir, "source.mkv")
	if err := os.WriteFile(input, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		err := run(t.Context(), []string{input})
		if err == nil || !strings.Contains(err.Error(), tool+" is required") {
			t.Fatalf("missing %s: %v", tool, err)
		}
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
}
