package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type track struct {
	TrackNumber  int
	Name         string
	LanguageCode string
	CodecName    string
	Format       string
}

type title struct {
	AudioList    []track
	SubtitleList []track
}

func scan(ctx context.Context, input string) (title, error) {
	out, err := exec.CommandContext(ctx, "HandBrakeCLI", "--scan", "--json", "-i", input).Output()
	if err != nil {
		return title{}, mediaError("HandBrake scan", err)
	}
	return parseScan(out)
}

func parseScan(out []byte) (title, error) {
	// HandBrake prefixes each JSON object (including its version) with a label.
	_, data, ok := bytes.Cut(out, []byte("JSON Title Set:"))
	if !ok {
		return title{}, errors.New("HandBrake found no video title")
	}
	var result struct{ TitleList []title }
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&result); err != nil {
		return title{}, fmt.Errorf("reading HandBrake scan: %w", err)
	}
	if len(result.TitleList) == 0 {
		return title{}, errors.New("HandBrake found no video title")
	}
	return result.TitleList[0], nil
}

type selection struct {
	audio     []track
	subtitles []track
	untagged  bool
	skipped   int
}

func selectTracks(t title) (selection, error) {
	var s selection
	var untagged []track
	for _, a := range t.AudioList {
		switch a.LanguageCode {
		case "eng":
			s.audio = append(s.audio, a)
		case "", "und":
			untagged = append(untagged, a)
		}
	}
	if len(s.audio) == 0 {
		if len(untagged) == 0 {
			return s, errors.New("no English or untagged audio found")
		}
		s.audio, s.untagged = untagged, true
	}
	for _, sub := range t.SubtitleList {
		if sub.LanguageCode != "eng" {
			continue
		}
		if sub.Format != "text" {
			s.skipped++
			continue
		}
		s.subtitles = append(s.subtitles, sub)
	}
	return s, nil
}

// Explicit track numbers prevent HandBrake from falling back to a foreign
// default track. Recreate the preset's stereo + surround pair for the first
// selection, then keep each additional English track in stereo.
func (s selection) args(stereo string) []string {
	var ids, codecs, mixes, rates []string
	add := func(n int, codec, mix, rate string) {
		ids = append(ids, strconv.Itoa(n))
		codecs = append(codecs, codec)
		mixes = append(mixes, mix)
		rates = append(rates, rate)
	}
	for i, a := range s.audio {
		add(a.TrackNumber, stereo, "stereo", "160")
		if i == 0 {
			codec := "ac3"
			if a.CodecName == "ac3" {
				codec = "copy:ac3"
			}
			add(a.TrackNumber, codec, "5point1", "640")
		}
	}
	var subIDs []string
	for _, sub := range s.subtitles {
		subIDs = append(subIDs, strconv.Itoa(sub.TrackNumber))
	}
	subs := strings.Join(subIDs, ",")
	if subs == "" {
		subs = "none"
	}
	return []string{"--preset", preset, "--format", "av_mp4", "--markers", "--optimize",
		"--audio", strings.Join(ids, ","), "--aencoder", strings.Join(codecs, ","),
		"--mixdown", strings.Join(mixes, ","), "--ab", strings.Join(rates, ","),
		"--subtitle", subs, "--subtitle-burned=none"}
}

func encode(ctx context.Context, input, output string, s selection) (bool, error) {
	for _, encoder := range []string{"ca_aac", "alac24"} {
		args := append(s.args(encoder), "-i", input, "-o", output)
		cmd := exec.CommandContext(ctx, "HandBrakeCLI", args...)
		cmd.Stdout = os.Stderr
		var log bytes.Buffer
		cmd.Stderr = &log
		err := cmd.Run()
		fmt.Fprintln(os.Stderr)
		if err == nil {
			return encoder == "alac24", nil
		}
		if encoder == "ca_aac" && ctx.Err() == nil && (bytes.Contains(log.Bytes(), []byte("Error creating an AudioConverter")) ||
			bytes.Contains(log.Bytes(), []byte("Failure to initialise thread 'AAC encoder (Apple)'"))) {
			fmt.Fprintln(os.Stderr, "Apple AAC unavailable. Using lossless intermediate audio and FFmpeg AAC.")
			continue
		}
		return false, fmt.Errorf("HandBrake encode: %w\n%s", err, strings.TrimSpace(log.String()))
	}
	return false, errors.New("HandBrake encode failed")
}

func (s selection) finish(ctx context.Context, input, encoded, output string, fallback bool) error {
	// Read chapters and tags from the original. HandBrake alone drops some
	// common fields (for example, Matroska comments and dates).
	args := []string{"-nostdin", "-v", "error", "-n", "-i", encoded, "-i", input,
		"-map", "0:v:0", "-map", "0:a", "-map", "0:s?", "-map", "1:v:disp:attached_pic?",
		"-map_metadata", "1", "-map_chapters", "1", "-c", "copy"}
	// HandBrake substitutes generic names such as "Stereo" for track titles.
	// The first audio source supplies both the AAC and Dolby Digital streams.
	names := func(kind string, tracks []track) {
		for i, track := range tracks {
			if track.Name != "" {
				args = append(args, fmt.Sprintf("-metadata:s:%s:%d", kind, i), "handler_name="+track.Name)
			}
		}
	}
	names("a", append([]track{s.audio[0]}, s.audio...))
	names("s", s.subtitles)
	if fallback {
		// Only the stereo tracks need AAC encoding. Track 1 is Dolby Digital.
		args = append(args, "-c:a", "aac", "-b:a", "160k", "-c:a:1", "copy")
	}
	args = append(args, "-movflags", "+faststart", output)
	if _, err := exec.CommandContext(ctx, "ffmpeg", args...).Output(); err != nil {
		return mediaError("FFmpeg", err)
	}
	return nil
}

func mediaError(stage string, err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Errorf("%s: %w\n%s", stage, err, strings.TrimSpace(string(exit.Stderr)))
	}
	return fmt.Errorf("%s: %w", stage, err)
}
