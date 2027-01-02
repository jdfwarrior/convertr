package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func encode(ctx context.Context, args []string, duration float64, start time.Time) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var position, speed float64
	lines := bufio.NewScanner(pipe)
	for lines.Scan() {
		key, value, _ := strings.Cut(lines.Text(), "=")
		switch key {
		case "out_time_us":
			us, _ := strconv.ParseInt(value, 10, 64)
			position = max(0, float64(us)/1e6)
		case "speed":
			speed, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(value), "x"), 64)
		case "progress":
			if value == "continue" {
				fmt.Fprintln(os.Stderr, progress(position, duration, speed, time.Since(start)))
			}
		}
	}
	if err := lines.Err(); err != nil {
		pipe.Close()
		cmd.Wait()
		return fmt.Errorf("reading FFmpeg progress: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("FFmpeg: %w", err)
	}
	return nil
}

func progress(position, duration, speed float64, elapsed time.Duration) string {
	done, eta := "unknown duration", "pending"
	if duration > 0 {
		done = fmt.Sprintf("%.1f%%", min(99.9, position/duration*100))
		if speed > 0 {
			remaining := max(0, duration-position) / speed
			eta = (time.Duration(remaining * 1e9)).Round(time.Second).String()
		}
	}
	return fmt.Sprintf("%s  %.2fx  ETA %s  elapsed %s", done, speed, eta, elapsed.Round(time.Second))
}
