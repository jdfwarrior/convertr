package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

func (s stream) metadata(spec string) []string {
	flag := "-metadata:s:" + spec
	args := []string{flag, "language=" + s.language()}
	if name := s.name(); name != "" {
		args = append(args, flag, "handler_name="+name, flag, "title="+name)
	}
	return args
}

func (s stream) audioCodec(surround, primary bool) string {
	rate, _ := strconv.Atoi(s.BitRate)
	if surround {
		if s.Codec == "ac3" && s.Channels > 0 && s.Channels <= 6 && rate <= 640000 && s.SampleRate == "48000" {
			return "copy"
		}
		return "ac3"
	}
	// Container bit rates for nominal 160k VBR AAC vary slightly.
	if s.Codec == "aac" && s.Profile == "LC" && s.Channels == 2 &&
		(s.SampleRate == "44100" || s.SampleRate == "48000") &&
		(!primary || (rate >= 152000 && rate <= 168000)) {
		return "copy"
	}
	return "aac"
}

// Pair the first selection with Dolby Digital. Keep subsequent tracks
// (often commentaries) in stereo and preserve their original order.
func (s selection) audioArgs(log io.Writer) []string {
	var args []string
	add := func(st stream, index int, surround bool) {
		spec := "a:" + strconv.Itoa(index)
		codec := st.audioCodec(surround, index == 0)
		args = append(args, "-map", fmt.Sprintf("0:%d", st.Index), "-c:"+spec, codec)
		disposition := "-default"
		if index == 0 {
			disposition = "+default"
		}
		args = append(args, "-disposition:"+spec, disposition)
		args = append(args, st.metadata(spec)...)
		switch codec {
		case "aac":
			args = append(args, "-ac:"+spec, "2", "-b:"+spec, "160k")
			if st.SampleRate != "44100" && st.SampleRate != "48000" {
				args = append(args, "-ar:"+spec, "48000")
			}
		case "ac3":
			// Keep mono/stereo sources in their original layout. Only downmix larger layouts.
			bitrate := "640k"
			if st.Channels <= 2 {
				bitrate = "224k"
			}
			args = append(args, "-ar:"+spec, "48000", "-b:"+spec, bitrate)
			if st.Channels > 6 {
				args = append(args, "-ac:"+spec, "6")
			}
		}
		role := "AAC stereo"
		if index == 0 {
			role += " (default)"
		} else if surround {
			role = "Dolby Digital"
		}
		fmt.Fprintf(log, "Audio %s → %s [%s]\n", st.description(), role, codec)
	}
	add(s.audio[0], 0, false)
	add(s.audio[0], 1, true)
	for i, st := range s.audio[1:] {
		add(st, i+2, false)
	}
	return args
}

func (s selection) args(input, output, format, crop string, log io.Writer) []string {
	args := []string{"-nostdin", "-v", "error", "-n", "-xerror", "-abort_on", "empty_output", "-nostats", "-stats_period", "1", "-progress", "pipe:1"}
	// Preserve the original timeline, including small codec delays. Transport
	// streams can start at arbitrary clock offsets and need FFmpeg's rebasing.
	if strings.Contains(format, "matroska") || strings.Contains(format, "mov") {
		args = append(args, "-copyts")
	}
	args = append(args, "-i", input, "-map", fmt.Sprintf("0:%d", s.video.Index), "-map_metadata", "0", "-map_chapters", "0")
	args = append(args, s.video.videoArgs(crop)...)
	args = append(args, s.audioArgs(log)...)
	for i, st := range s.subtitles {
		spec := "s:" + strconv.Itoa(i)
		codec := "mov_text"
		if st.Codec == "mov_text" {
			codec = "copy"
		}
		// Request source dispositions even when the foreign default was dropped.
		var flags []string
		if st.Disposition.Default != 0 {
			flags = append(flags, "default")
		}
		if st.Disposition.Forced != 0 {
			flags = append(flags, "forced")
		}
		if st.Disposition.HearingImpaired != 0 {
			flags = append(flags, "hearing_impaired")
		}
		if len(flags) == 0 {
			flags = append(flags, "0")
		}
		args = append(args, "-map", fmt.Sprintf("0:%d", st.Index), "-c:"+spec, codec, "-disposition:"+spec, strings.Join(flags, "+"))
		args = append(args, st.metadata(spec)...)
		fmt.Fprintf(log, "Subtitle %s → %s\n", st.description(), codec)
	}
	for i, st := range s.covers {
		spec := "v:" + strconv.Itoa(i+1)
		args = append(args, "-map", fmt.Sprintf("0:%d", st.Index), "-c:"+spec, "copy", "-disposition:"+spec, "attached_pic")
	}
	// A timebase derived from all streams can overflow the MP4 chapter duration field.
	return append(args, "-movie_timescale", "1000", "-movflags", "+faststart", "-f", "mp4", output)
}
