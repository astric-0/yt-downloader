package downloader

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/astric-0/yt-downloader/internal/deps"
)

func TestNewDefaultsAndFromReport(t *testing.T) {
	d := New("", "")
	if d.ytdlpPath != "yt-dlp" {
		t.Fatalf("expected default ytdlpPath 'yt-dlp', got %q", d.ytdlpPath)
	}

	report := deps.Report{
		YTDLP:  deps.BinaryStatus{Path: `C:\bin\yt-dlp.exe`},
		FFmpeg: deps.BinaryStatus{Path: `C:\bin\ffmpeg.exe`},
	}
	d2 := NewFromReport(report)
	if d2.ytdlpPath != report.YTDLP.Path || d2.ffmpegPath != report.FFmpeg.Path {
		t.Fatalf("unexpected paths from report: %+v", d2)
	}
}

func TestBuildMetadataArgs(t *testing.T) {
	d := New("yt-dlp", `C:\tools\ffmpeg.exe`)
	got := d.buildMetadataArgs("https://youtu.be/abc123")
	want := []string{
		"--dump-json",
		"--no-playlist",
		"--no-warnings",
		"--ffmpeg-location", `C:\tools\ffmpeg.exe`,
		"https://youtu.be/abc123",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildMetadataArgs() =\n  %v\nwant:\n  %v", got, want)
	}

	dNoFFmpeg := New("yt-dlp", "")
	gotNoFFmpeg := dNoFFmpeg.buildMetadataArgs("https://youtu.be/abc123")
	for _, arg := range gotNoFFmpeg {
		if arg == "--ffmpeg-location" {
			t.Fatalf("did not expect --ffmpeg-location when ffmpegPath is empty")
		}
	}
}

func TestBuildDownloadArgsDefaults(t *testing.T) {
	d := New("yt-dlp", `C:\tools\ffmpeg.exe`)
	got := d.buildDownloadArgs(DownloadOptions{
		URL:       "https://youtu.be/abc123",
		OutputDir: filepath.Join("C:", "Videos"),
	})

	wantOutput := filepath.Join("C:", "Videos", DefaultOutputTemplate)
	assertContainsPair(t, got, "-f", editingFormatSelector(0))
	assertContainsPair(t, got, "--merge-output-format", DefaultMergeFormat)
	assertContainsPair(t, got, "-o", wantOutput)
	assertContainsPair(t, got, "--ffmpeg-location", `C:\tools\ffmpeg.exe`)
	if got[len(got)-1] != "https://youtu.be/abc123" {
		t.Fatalf("expected URL as last arg, got %q", got[len(got)-1])
	}
}

func TestBuildDownloadArgsCustomOptions(t *testing.T) {
	d := New("yt-dlp", "")
	got := d.buildDownloadArgs(DownloadOptions{
		URL:            "https://youtu.be/xyz",
		OutputTemplate: "%(id)s.%(ext)s",
		MaxHeight:      1080,
		MergeFormat:    "mkv",
		ExtraArgs:      []string{"--download-sections", "*00:10-00:25"},
	})

	assertContainsPair(t, got, "-o", filepath.Join(".", "%(id)s.%(ext)s"))
	assertContainsPair(t, got, "--merge-output-format", "mkv")
	assertContainsPair(t, got, "--download-sections", "*00:10-00:25")

	formatVal := valueAfter(got, "-f")
	if !strings.Contains(formatVal, "height<=1080") {
		t.Fatalf("expected height<=1080 in format selector, got %q", formatVal)
	}
}

func TestBuildDownloadArgsAudioOnly(t *testing.T) {
	d := New("yt-dlp", "")
	got := d.buildDownloadArgs(DownloadOptions{
		URL:         "https://youtu.be/xyz",
		OutputDir:   "out",
		AudioOnly:   true,
		AudioFormat: "mp3",
	})

	assertContainsPair(t, got, "-f", "bestaudio/best")
	assertContainsPair(t, got, "--audio-format", "mp3")
	if valueAfter(got, "--merge-output-format") != "" {
		t.Fatalf("did not expect --merge-output-format for audio-only download: %v", got)
	}
	if p := ResolveFullVideoOutputPath(DownloadOptions{OutputDir: "out", AudioOnly: true, AudioFormat: "mp3"}, "My Video", "xyz"); p != filepath.Join("out", "My Video [xyz].mp3") {
		t.Fatalf("unexpected audio-only output path: %q", p)
	}
}

func TestParseMetadata(t *testing.T) {
	raw := []byte(`{
		"id": "abc123",
		"title": "Test Video",
		"channel": "Creator",
		"duration": 125.5,
		"upload_date": "20261128",
		"formats": [
			{"format_id": "137", "ext": "mp4", "height": 1080, "vcodec": "avc1.640028", "acodec": "none"}
		]
	}`)

	info, err := ParseMetadata(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.ID != "abc123" || info.Title != "Test Video" || info.Duration != 125.5 {
		t.Fatalf("unexpected VideoInfo: %+v", info)
	}
	if len(info.Formats) != 1 || info.Formats[0].FormatID != "137" {
		t.Fatalf("unexpected Formats: %+v", info.Formats)
	}

	if _, err := ParseMetadata([]byte("{invalid")); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestParseProgressLine(t *testing.T) {
	p, ok := parseProgressLine("YTD_PROGRESS|downloading| 45.2%| 12.3MiB| 27.2MiB| 2.1MiB/s|00:07")
	if !ok {
		t.Fatal("expected progress line to parse")
	}
	if p.Status != "downloading" || p.Percent != 45.2 || p.Downloaded != "12.3MiB" || p.Total != "27.2MiB" || p.Speed != "2.1MiB/s" || p.ETA != "00:07" {
		t.Fatalf("unexpected Progress: %+v", p)
	}

	if _, ok := parseProgressLine("[download] Destination: video.mp4"); ok {
		t.Fatal("expected non-progress line to be ignored")
	}
	if _, ok := parseProgressLine("YTD_PROGRESS|incomplete|line"); ok {
		t.Fatal("expected malformed progress line to be ignored")
	}
}

func TestFetchMetadataAndDownload(t *testing.T) {
	d := New("yt-dlp", "")

	if _, err := d.FetchMetadata(context.Background(), "   "); err == nil {
		t.Fatal("expected error for empty URL in FetchMetadata")
	}
	if err := d.Download(context.Background(), DownloadOptions{}); err == nil {
		t.Fatal("expected error for empty URL in Download")
	}

	d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"id":"v1","title":"Demo"}`), nil
	}
	info, err := d.FetchMetadata(context.Background(), "https://youtu.be/v1")
	if err != nil {
		t.Fatalf("FetchMetadata failed: %v", err)
	}
	if info.ID != "v1" || info.Title != "Demo" {
		t.Fatalf("unexpected VideoInfo: %+v", info)
	}

	d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("exit status 1")
	}
	if _, err := d.FetchMetadata(context.Background(), "https://youtu.be/v1"); err == nil {
		t.Fatal("expected FetchMetadata error when command fails")
	}

	var updates []Progress
	d.streamCmd = func(_ context.Context, _ string, _ []string, onLine func(string)) error {
		onLine("other output")
		onLine("YTD_PROGRESS|downloading|50.0%|5MiB|10MiB|1MiB/s|00:05")
		onLine("YTD_PROGRESS|finished|100.0%|10MiB|10MiB|1MiB/s|00:00")
		return nil
	}
	err = d.Download(context.Background(), DownloadOptions{
		URL:        "https://youtu.be/v1",
		OnProgress: func(p Progress) { updates = append(updates, p) },
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if len(updates) != 2 || updates[0].Percent != 50.0 || updates[1].Status != "finished" {
		t.Fatalf("unexpected progress updates: %+v", updates)
	}

	d.streamCmd = func(_ context.Context, _ string, _ []string, _ func(string)) error {
		return errors.New("network error")
	}
	if err := d.Download(context.Background(), DownloadOptions{URL: "https://youtu.be/v1"}); err == nil {
		t.Fatal("expected Download error when streamCmd fails")
	}
}

func assertContainsPair(t *testing.T, args []string, flag, val string) {
	t.Helper()
	got := valueAfter(args, flag)
	if got != val {
		t.Fatalf("expected %s %q, got %q (args: %v)", flag, val, got, args)
	}
}

func valueAfter(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}
