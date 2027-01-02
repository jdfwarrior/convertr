package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const preset = "Apple 1080p60 Surround"

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "convertr:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 2 && args[0] == "--" {
		args = args[1:]
	} else if len(args) == 1 {
		switch args[0] {
		case "-h", "--help":
			fmt.Printf("Usage: convertr VIDEO\n\nConvert one video for %s.\nWrites VIDEO.mp4 (VIDEO.converted.mp4 for MP4 input) alongside the source.\nRequires ffmpeg and ffprobe on PATH.\n", preset)
			return nil
		case "--version":
			fmt.Println(version)
			return nil
		}
	}
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: convertr VIDEO")
	}
	input, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	info, err := os.Stat(input)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("provide a single video file")
	}
	output := outputPath(input)
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("output already exists: %s", output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s is required on PATH (brew install ffmpeg)", tool)
		}
	}
	if err := convert(ctx, input, output, info.Size()); err != nil {
		if ctx.Err() != nil {
			return errors.New("conversion canceled")
		}
		return err
	}
	fmt.Println(output)
	return nil
}

func outputPath(input string) string {
	ext := filepath.Ext(input)
	if ext == filepath.Base(input) {
		return input + ".mp4"
	}
	stem := strings.TrimSuffix(input, ext)
	if strings.EqualFold(ext, ".mp4") {
		stem += ".converted"
	}
	return stem + ".mp4"
}

func convert(ctx context.Context, input, output string, size int64) error {
	start := time.Now()
	fmt.Fprintln(os.Stderr, "Scanning tracks…")
	src, err := scan(ctx, input)
	if err != nil {
		return err
	}
	tracks, err := selectTracks(src)
	if err != nil {
		return err
	}
	if tracks.untagged {
		fmt.Fprintln(os.Stderr, "Warning: No audio tagged English. Keeping untagged audio.")
	}
	for _, st := range tracks.skipped {
		fmt.Fprintf(os.Stderr, "Warning: Skipping unsupported English bitmap or unknown subtitle #%d (%s). MP4 requires text subtitles.\n", st.Index, st.Codec)
	}
	duration, _ := strconv.ParseFloat(src.Format.Duration, 64)
	video := tracks.video
	for _, data := range video.SideData {
		if data.DVProfile == 5 {
			return errors.New("Dolby Vision profile 5 has no compatible HDR base layer")
		}
	}
	var crop string
	if reason := video.encodeReason(); reason == "" {
		fmt.Fprintf(os.Stderr, "Video #%d: copying compatible progressive H.264 %s %dx%d %s fps.\n", video.Index, video.Profile, video.Width, video.Height, video.FrameRate)
	} else {
		fmt.Fprintf(os.Stderr, "Video #%d: re-encoding with libx264 because %s. Checking for black bars…\n", video.Index, reason)
		crop = detectCrop(ctx, input, video, duration)
		if crop != "" {
			fmt.Fprintln(os.Stderr, "Cropping to", crop)
		}
	}
	dir, err := os.MkdirTemp(filepath.Dir(output), ".convertr-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	finished := filepath.Join(dir, "finished.mp4")
	args := tracks.args(input, finished, src.Format.Name, crop, os.Stderr)
	if err := encode(ctx, args, duration, start); err != nil {
		return err
	}
	info, err := os.Stat(finished)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A competing writer may have created output during a long encode.
	// Linking the completed file never replaces an existing destination.
	if err := os.Link(finished, output); err != nil {
		return err
	}
	elapsed := time.Since(start)
	fmt.Fprintf(os.Stderr, "100%% complete  ETA 0s  elapsed %s", elapsed.Round(time.Millisecond))
	if duration > 0 {
		fmt.Fprintf(os.Stderr, "  average %.1fx", duration/elapsed.Seconds())
	}
	fmt.Fprintf(os.Stderr, "  original %d bytes  converted %d bytes\n", size, info.Size())
	return nil
}
