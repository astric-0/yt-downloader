package downloader

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		input   string
		want    float64
		wantErr bool
	}{
		{input: "00:30", want: 30},
		{input: "05:12", want: 312},
		{input: "01:12:30", want: 4350},
		{input: " 00:01:05.5 ", want: 65.5},
		{input: "120:00", want: 7200},
		{input: "", wantErr: true},
		{input: "   ", wantErr: true},
		{input: "30", wantErr: true},
		{input: "01:02:03:04", wantErr: true},
		{input: "01:60:00", wantErr: true},
		{input: "00:60", wantErr: true},
		{input: "-01:00", wantErr: true},
		{input: "01:-05", wantErr: true},
		{input: "ab:cd", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseTimestamp(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseTimestamp(%q) expected error, got %v", tc.input, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseTimestamp(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseTimestamp(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestValidateClipRange(t *testing.T) {
	start, end, err := ValidateClipRange("01:00", "01:30", 120)
	if err != nil || start != 60 || end != 90 {
		t.Fatalf("unexpected result: start=%v end=%v err=%v", start, end, err)
	}

	if _, _, err := ValidateClipRange("01:30", "01:30", 120); err == nil {
		t.Fatal("expected error when end == start")
	}
	if _, _, err := ValidateClipRange("02:00", "01:00", 120); err == nil {
		t.Fatal("expected error when end < start")
	}
	if _, _, err := ValidateClipRange("01:00", "02:30", 120); err == nil {
		t.Fatal("expected error when end exceeds video duration")
	}
	if _, _, err := ValidateClipRange("01:00", "02:30", 0); err != nil {
		t.Fatalf("expected duration=0 to skip bounds check, got %v", err)
	}
}

func TestApplyPadding(t *testing.T) {
	s, e := ApplyPadding(1, 58, 2, 59)
	if s != 0 || e != 59 {
		t.Fatalf("expected clamped padding [0, 59], got [%v, %v]", s, e)
	}

	s, e = ApplyPadding(10, 20, 2.5, 0)
	if s != 7.5 || e != 22.5 {
		t.Fatalf("expected [7.5, 22.5], got [%v, %v]", s, e)
	}
}

func TestSanitizeFilenameAndFullVideoRename(t *testing.T) {
	got := SanitizeFilename(`  My: "Best" Clip? <1/2>.. `)
	want := "My- -Best- Clip- -1-2-"
	if got != want {
		t.Fatalf("SanitizeFilename() = %q, want %q", got, want)
	}
	if SanitizeFilename("...") != "clip" {
		t.Fatalf("expected fallback 'clip' for empty sanitized name")
	}

	d := New("yt-dlp", "")
	args := d.buildDownloadArgs(DownloadOptions{
		URL:       "https://youtu.be/abc",
		OutputDir: filepath.Join("C:", "Videos"),
		Name:      `Stream: Day 1?`,
	})
	assertContainsPair(t, args, "-o", filepath.Join("C:", "Videos", "Stream- Day 1-.%(ext)s"))

	argsPrecedence := d.buildDownloadArgs(DownloadOptions{
		URL:            "https://youtu.be/abc",
		Name:           "Ignored",
		OutputTemplate: "%(id)s.%(ext)s",
	})
	assertContainsPair(t, argsPrecedence, "-o", filepath.Join(".", "%(id)s.%(ext)s"))
}

func TestBuildClipArgs(t *testing.T) {
	d := New("yt-dlp", `C:\tools\ffmpeg.exe`)

	// Default naming uses unpadded timestamps while --download-sections uses padded timestamps.
	args, outPath := d.buildClipArgs(
		ClipDownloadOptions{
			URL:            "https://youtu.be/abc",
			OutputDir:      filepath.Join("C:", "Clips"),
			ForceKeyframes: true,
		},
		ClipSpec{Start: "01:12:30", End: "01:14:00"},
		4350, 4440, 4348, 4442,
	)
	wantOut := filepath.Join("C:", "Clips", "%(title)s [01-12-30 to 01-14-00].%(ext)s")
	if outPath != wantOut {
		t.Fatalf("outPath = %q, want %q", outPath, wantOut)
	}
	assertContainsPair(t, args, "-o", wantOut)
	assertContainsPair(t, args, "--download-sections", "*01:12:28-01:14:02")
	assertContainsPair(t, args, "--merge-output-format", DefaultMergeFormat)
	assertContainsFlag(t, args, "--force-keyframes-at-cuts")

	// Audio-only clip with custom Name, OutputDir, and default WAV format.
	audioArgs, audioOut := d.buildClipArgs(
		ClipDownloadOptions{
			URL:       "https://youtu.be/abc",
			OutputDir: filepath.Join("C:", "Clips"),
		},
		ClipSpec{
			Start:     "00:10",
			End:       "00:25",
			Name:      "Intro/Hook",
			OutputDir: filepath.Join("C:", "Audio"),
			AudioOnly: true,
		},
		10, 25, 10, 25,
	)
	wantAudioOut := filepath.Join("C:", "Audio", "Intro-Hook.%(ext)s")
	if audioOut != wantAudioOut {
		t.Fatalf("audioOut = %q, want %q", audioOut, wantAudioOut)
	}
	assertContainsPair(t, audioArgs, "-o", wantAudioOut)
	assertContainsPair(t, audioArgs, "-f", "bestaudio/best")
	assertContainsPair(t, audioArgs, "--audio-format", DefaultAudioFormat)
	assertContainsFlag(t, audioArgs, "-x")
	if valueAfter(audioArgs, "--merge-output-format") != "" {
		t.Fatalf("did not expect --merge-output-format for audio-only clip")
	}
}

func TestDownloadClipsBatchResilience(t *testing.T) {
	d := New("yt-dlp", "")

	if _, err := d.DownloadClips(context.Background(), ClipDownloadOptions{}); err == nil {
		t.Fatal("expected error for empty URL")
	}
	if _, err := d.DownloadClips(context.Background(), ClipDownloadOptions{URL: "https://youtu.be/v1"}); err == nil {
		t.Fatal("expected error for empty Clips")
	}
	if _, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL:            "https://youtu.be/v1",
		PaddingSeconds: -1,
		Clips:          []ClipSpec{{Start: "00:00", End: "00:10"}},
	}); err == nil {
		t.Fatal("expected error for negative PaddingSeconds")
	}

	callCount := 0
	d.streamCmd = func(_ context.Context, _ string, _ []string, onLine func(string)) error {
		callCount++
		if callCount == 1 {
			return errors.New("network timeout")
		}
		onLine("YTD_PROGRESS|finished|100.0%|5MiB|5MiB|2MiB/s|00:00")
		return nil
	}

	var progressClipIdx []int
	results, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL:            "https://youtu.be/v1",
		Duration:       100,
		PaddingSeconds: 2,
		Clips: []ClipSpec{
			{Start: "00:50", End: "00:40", Name: "bad-range"},
			{Start: "00:05", End: "00:15", Name: "fails-download"},
			{Start: "00:20", End: "00:30", Name: "succeeds", AudioOnly: true, AudioFormat: "mp3"},
		},
		OnProgress: func(clipIndex int, _ Progress) {
			progressClipIdx = append(progressClipIdx, clipIndex)
		},
	})
	if err != nil {
		t.Fatalf("DownloadClips returned unexpected top-level error: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if results[0].Err == nil {
		t.Fatal("expected clip 0 (invalid range) to fail")
	}
	if results[1].Err == nil {
		t.Fatal("expected clip 1 (streamCmd error) to fail")
	}
	if results[2].Err != nil {
		t.Fatalf("expected clip 2 to succeed, got %v", results[2].Err)
	}
	if len(progressClipIdx) != 1 || progressClipIdx[0] != 2 {
		t.Fatalf("expected progress callback for clip index 2, got %v", progressClipIdx)
	}
}

func assertContainsFlag(t *testing.T, args []string, flag string) {
	t.Helper()
	for _, a := range args {
		if a == flag {
			return
		}
	}
	t.Fatalf("expected flag %q in args %v", flag, args)
}
