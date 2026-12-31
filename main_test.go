package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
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

func TestSelection(t *testing.T) {
	src, err := parseScan([]byte(`Version: {"Name":"HandBrake"}
JSON Title Set: {"TitleList":[{
"AudioList":[{"TrackNumber":1,"LanguageCode":"spa"},{"TrackNumber":2,"LanguageCode":"und"},
{"TrackNumber":3,"LanguageCode":"eng","CodecName":"ac3"},{"TrackNumber":4,"LanguageCode":"eng"}],
"SubtitleList":[{"TrackNumber":1,"LanguageCode":"fra","Format":"text"},
{"TrackNumber":2,"LanguageCode":"eng","Format":"text"},
{"TrackNumber":3,"LanguageCode":"eng","Format":"bitmap"},
{"TrackNumber":4,"LanguageCode":"eng","Format":"text"},
{"TrackNumber":5,"LanguageCode":"und","Format":"text"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s, err := selectTracks(src)
	if err != nil || s.untagged || s.skipped != 1 {
		t.Fatalf("%+v, %v", s, err)
	}
	args := s.args("ca_aac")
	for option, want := range map[string]string{
		"--preset": "Apple 1080p60 Surround", "--audio": "3,3,4", "--aencoder": "ca_aac,copy:ac3,ca_aac",
		"--subtitle": "2,4", "--format": "av_mp4",
	} {
		checkOption(t, args, option, want)
	}
	for _, flag := range []string{"--markers", "--optimize", "--subtitle-burned=none"} {
		if !slices.Contains(args, flag) {
			t.Errorf("missing %s", flag)
		}
	}
}

func checkOption(t *testing.T, args []string, option, want string) {
	t.Helper()
	i := slices.Index(args, option)
	if i < 0 || i+1 >= len(args) || args[i+1] != want {
		t.Errorf("expected %s %s in %q", option, want, args)
	}
}

func TestUntaggedFallback(t *testing.T) {
	audio := []track{{TrackNumber: 1, LanguageCode: "deu"}, {TrackNumber: 2, LanguageCode: "und"}, {TrackNumber: 3}}
	s, err := selectTracks(title{AudioList: audio})
	if err != nil || !s.untagged {
		t.Fatalf("%+v, %v", s, err)
	}
	args := s.args("alac24")
	checkOption(t, args, "--audio", "2,2,3")
	checkOption(t, args, "--aencoder", "alac24,ac3,alac24")
	checkOption(t, args, "--subtitle", "none")
	for _, list := range [][]track{nil, audio[:1]} {
		if _, err := selectTracks(title{AudioList: list}); err == nil {
			t.Error("expected missing audio error")
		}
	}
}

func TestInvalidScan(t *testing.T) {
	for _, out := range []string{"", "JSON Title Set: {", "JSON Title Set: {\"TitleList\":[]}"} {
		if _, err := parseScan([]byte(out)); err == nil {
			t.Errorf("accepted %s", out)
		}
	}
}
