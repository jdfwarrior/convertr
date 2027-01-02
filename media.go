package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type stream struct {
	Index         int
	Kind          string `json:"codec_type"`
	Codec         string `json:"codec_name"`
	Profile       string
	Level         int
	Width, Height int
	PixelFormat   string `json:"pix_fmt"`
	BitDepth      string `json:"bits_per_raw_sample"`
	FieldOrder    string `json:"field_order"`
	FrameRate     string `json:"r_frame_rate"`
	AverageRate   string `json:"avg_frame_rate"`
	Transfer      string `json:"color_transfer"`
	Primaries     string `json:"color_primaries"`
	ColorSpace    string `json:"color_space"`
	BitRate       string `json:"bit_rate"`
	Channels      int
	SampleRate    string `json:"sample_rate"`
	Tags          struct {
		Language, Title string
		Handler         string `json:"handler_name"`
	}
	Disposition struct {
		Default, Forced int
		Attached        int `json:"attached_pic"`
		Still           int `json:"still_image"`
		Thumbnails      int `json:"timed_thumbnails"`
		HearingImpaired int `json:"hearing_impaired"`
	}
	SideData []struct {
		DVProfile int `json:"dv_profile"`
	} `json:"side_data_list"`
}

func (s stream) name() string {
	if s.Tags.Title != "" {
		return s.Tags.Title
	}
	return s.Tags.Handler
}

func (s stream) description() string {
	desc := fmt.Sprintf("#%d %s (%s)", s.Index, s.language(), s.Codec)
	if name := s.name(); name != "" {
		desc += fmt.Sprintf(" %q", name)
	}
	return desc
}

func (s stream) language() string {
	lang := strings.ToLower(strings.TrimSpace(s.Tags.Language))
	switch strings.SplitN(lang, "-", 2)[0] {
	case "en", "eng", "english":
		return "eng"
	case "", "und":
		return "und"
	}
	return lang
}

type probe struct {
	Streams []stream
	Format  struct {
		Name     string `json:"format_name"`
		Duration string
	}
}

func scan(ctx context.Context, input string) (probe, error) {
	var src probe
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams",
		"-show_entries", "format=format_name,duration", "-of", "json", input).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return src, fmt.Errorf("ffprobe: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return src, err
	}
	if err := json.Unmarshal(out, &src); err != nil {
		return src, fmt.Errorf("reading ffprobe output: %w", err)
	}
	return src, nil
}

type selection struct {
	video                             stream
	audio, subtitles, covers, skipped []stream
	untagged                          bool
}

func selectTracks(src probe) (selection, error) {
	var s selection
	var untagged []stream
	for _, st := range src.Streams {
		switch st.Kind {
		case "video":
			switch {
			case st.Disposition.Attached != 0:
				if st.Codec == "mjpeg" || st.Codec == "png" || st.Codec == "bmp" {
					s.covers = append(s.covers, st)
				}
			case st.Disposition.Still != 0 || st.Disposition.Thumbnails != 0:
				continue
			case s.video.Kind == "" || st.Disposition.Default > s.video.Disposition.Default:
				s.video = st
			}
		case "audio":
			switch st.language() {
			case "eng":
				s.audio = append(s.audio, st)
			case "und":
				untagged = append(untagged, st)
			}
		case "subtitle":
			if st.language() != "eng" {
				continue
			}
			switch st.Codec {
			case "ass", "ssa", "subrip", "srt", "mov_text", "text", "webvtt", "eia_608",
				"jacosub", "microdvd", "mpl2", "pjs", "realtext", "sami", "stl",
				"subviewer", "subviewer1", "vplayer":
				s.subtitles = append(s.subtitles, st)
			default:
				s.skipped = append(s.skipped, st)
			}
		}
	}
	if s.video.Kind == "" {
		return s, errors.New("no video stream found")
	}
	if len(s.audio) == 0 {
		if len(untagged) == 0 {
			return s, errors.New("no English or untagged audio found")
		}
		s.audio, s.untagged = untagged, true
	}
	return s, nil
}
