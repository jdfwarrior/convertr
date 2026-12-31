package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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
			fmt.Printf("Usage: convertr VIDEO\n\nConvert one video with HandBrake's %s preset.\nWrites VIDEO.mp4 (VIDEO.converted.mp4 for MP4 input) alongside the source.\nRequires HandBrakeCLI and ffmpeg on PATH.\n", preset)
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
	for _, tool := range []string{"HandBrakeCLI", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s is required on PATH (brew install handbrake ffmpeg)", tool)
		}
	}
	if err := convert(ctx, input, output); err != nil {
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

func convert(ctx context.Context, input, output string) error {
	fmt.Fprintln(os.Stderr, "Scanning tracks…")
	source, err := scan(ctx, input)
	if err != nil {
		return err
	}
	tracks, err := selectTracks(source)
	if err != nil {
		return err
	}
	if tracks.untagged {
		fmt.Fprintln(os.Stderr, "No audio tagged English. Keeping untagged audio.")
	}
	if tracks.skipped > 0 {
		fmt.Fprintf(os.Stderr, "Skipping %d English bitmap subtitle track(s) unsupported by MP4.\n", tracks.skipped)
	}
	dir, err := os.MkdirTemp(filepath.Dir(output), ".convertr-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	encoded := filepath.Join(dir, "encoded.mp4")
	finished := filepath.Join(dir, "finished.mp4")
	fmt.Fprintln(os.Stderr, "Encoding with", preset)
	fallback, err := encode(ctx, input, encoded, tracks)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Copying metadata and optimizing for streaming…")
	if err := tracks.finish(ctx, input, encoded, finished, fallback); err != nil {
		return err
	}
	// A competing writer may have created output during a long encode.
	// Linking the completed file never replaces an existing destination.
	return os.Link(finished, output)
}
