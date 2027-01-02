package main

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func frameRate(value string) float64 {
	n, d, ok := strings.Cut(value, "/")
	num, err := strconv.Atoi(n)
	if err != nil || num <= 0 {
		return 0
	}
	if !ok {
		return float64(num)
	}
	den, err := strconv.Atoi(d)
	if err != nil || den <= 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func (v stream) rate() float64 {
	return max(frameRate(v.FrameRate), frameRate(v.AverageRate))
}

func (v stream) hdr() bool {
	return v.Transfer == "smpte2084" || v.Transfer == "arib-std-b67"
}

// An empty reason means that remuxing is sufficient.
func (v stream) encodeReason() string {
	if v.hdr() {
		return "HDR " + v.Transfer + " needs SDR tone mapping"
	}
	if v.Codec != "h264" {
		return "source codec is " + v.Codec
	}
	switch v.Profile {
	case "Constrained Baseline", "Baseline", "Main", "High":
	default:
		return "unsupported H.264 profile " + v.Profile
	}
	if v.Level < 9 || v.Level > 42 {
		return fmt.Sprintf("unknown or unsupported H.264 level %d", v.Level)
	}
	if v.Width <= 0 || v.Height <= 0 || v.Width > 1920 || v.Height > 1080 || v.Width%2 != 0 || v.Height%2 != 0 {
		return fmt.Sprintf("unsupported dimensions %dx%d", v.Width, v.Height)
	}
	if rate := v.rate(); rate == 0 || rate > 60 {
		return fmt.Sprintf("unknown or excessive frame rate (%s, average %s)", v.FrameRate, v.AverageRate)
	}
	if v.BitDepth != "" && v.BitDepth != "8" {
		return "unsupported bit depth " + v.BitDepth
	}
	if v.PixelFormat != "yuv420p" {
		return "pixel format is " + v.PixelFormat
	}
	if v.FieldOrder != "progressive" {
		return "interlaced or unknown field order"
	}
	bitrate, _ := strconv.Atoi(v.BitRate)
	if bitrate > 62500000 {
		return "bit rate exceeds High 4.2"
	}
	return ""
}

func (v stream) videoArgs(crop string) []string {
	if v.encodeReason() == "" {
		return []string{"-c:v:0", "copy"}
	}
	var filters []string
	if v.FieldOrder != "progressive" {
		filters = append(filters, "bwdif=mode=send_frame:deint=interlaced")
	}
	if crop != "" {
		filters = append(filters, "crop="+crop)
	}
	// Leave the original timestamps alone below the preset's ceiling.
	if rate := v.rate(); rate == 0 || rate > 60 {
		filters = append(filters, "fps=60")
	}
	scale := "scale=w='min(iw,1920)':h='min(ih,1080)':force_original_aspect_ratio=decrease:force_divisible_by=2:flags=lanczos"
	if v.hdr() {
		// Use swscale's perceptual tone and gamut mapping, including on
		// Homebrew installations built without the optional zscale filter.
		if v.Primaries == "" || v.Primaries == "unknown" {
			scale += ":in_primaries=bt2020"
		}
		if v.ColorSpace == "" || v.ColorSpace == "unknown" {
			scale += ":in_color_matrix=bt2020"
		}
		scale += ":intent=perceptual:out_primaries=bt709:out_transfer=bt709:out_color_matrix=bt709:out_range=tv"
	}
	filters = append(filters, scale, "format=yuv420p")
	return []string{"-c:v:0", "libx264", "-preset:v:0", "medium", "-crf:v:0", "22",
		"-profile:v:0", "high", "-level:v:0", "4.2", "-maxrate:v:0", "62500k", "-bufsize:v:0", "62500k",
		"-fps_mode:v:0", "vfr", "-filter:v:0", strings.Join(filters, ",")}
}

// Only remove stable, centered bars. A dark scene, variable aspect ratio,
// failed seek or insufficient evidence should leave the entire frame intact.
func detectCrop(ctx context.Context, input string, v stream, duration float64) string {
	if duration <= 0 {
		return ""
	}
	var crop string
	for _, part := range []float64{0.15, 0.50, 0.80} {
		out, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error",
			"-ss", fmt.Sprintf("%.6f", duration*part), "-i", input, "-map", fmt.Sprintf("0:%d", v.Index),
			"-frames:v", "12", "-vf", "cropdetect=limit=0.094:round=2,metadata=print:file=-",
			"-f", "null", "-").Output()
		if err != nil {
			return ""
		}
		sample := cropSample(string(out), v.Width, v.Height)
		if sample == "" || (crop != "" && sample != crop) {
			return ""
		}
		crop = sample
	}
	return crop
}

func cropSample(out string, width, height int) string {
	// cropdetect accumulates the largest visible area in each sample.
	values := make(map[string]int)
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[strings.TrimPrefix(key, "lavfi.cropdetect.")], _ = strconv.Atoi(value)
		}
	}
	w, h, x, y := values["w"], values["h"], values["x"], values["y"]
	if w < width/2 || h < height/2 || x < 0 || y < 0 ||
		w+2*x != width || h+2*y != height || (x < 4 && y < 4) {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d", w, h, x, y)
}
