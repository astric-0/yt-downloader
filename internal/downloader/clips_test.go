package downloader

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

	d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("resolve failed; test fallback")
	}

	callCount := 0
	var mu sync.Mutex
	d.streamCmd = func(_ context.Context, _ string, _ []string, onLine func(string)) error {
		mu.Lock()
		callCount++
		c := callCount
		mu.Unlock()
		if c == 1 {
			return errors.New("network timeout")
		}
		onLine("YTD_PROGRESS|finished|100.0%|5MiB|5MiB|2MiB/s|00:00")
		return nil
	}

	var progressEvents []struct {
		idx    int
		status string
	}
	results, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL:            "https://youtu.be/v1",
		Duration:       100,
		PaddingSeconds: 2,
		MaxConcurrency: 1,
		Clips: []ClipSpec{
			{Start: "00:50", End: "00:40", Name: "bad-range"},
			{Start: "00:05", End: "00:15", Name: "fails-download"},
			{Start: "00:20", End: "00:30", Name: "succeeds", AudioOnly: true, AudioFormat: "mp3"},
		},
		OnProgress: func(clipIndex int, p Progress) {
			mu.Lock()
			progressEvents = append(progressEvents, struct {
				idx    int
				status string
			}{clipIndex, p.Status})
			mu.Unlock()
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
	if len(progressEvents) != 4 || progressEvents[0].idx != 1 || progressEvents[3].idx != 2 || progressEvents[3].status != "finished" {
		t.Fatalf("unexpected progress events: %+v", progressEvents)
	}
}

func TestParseFFmpegProgressLine(t *testing.T) {
	line := "frame=  120 fps= 60 q=-1.0 size=    1024kB time=00:00:05.00 bitrate=1677.7kbits/s speed=2.50x"
	p, ok := parseClipProgressLine(line, 20.0)
	if !ok {
		t.Fatal("expected ffmpeg progress line to parse")
	}
	if p.Status != "downloading" || p.Percent != 25.0 || p.Speed != "2.50x" {
		t.Fatalf("unexpected parsed progress: %+v", p)
	}

	if _, ok := parseClipProgressLine("frame=1 time=N/A speed=N/A", 20.0); ok {
		t.Fatal("expected time=N/A to be ignored")
	}
}

func TestScanLinesWithCarriageReturn(t *testing.T) {
	var lines []string
	scanLines(strings.NewReader("line1\rline2\r\nline3\n"), func(l string) {
		lines = append(lines, l)
	})
	if len(lines) != 3 || lines[0] != "line1" || lines[1] != "line2" || lines[2] != "line3" {
		t.Fatalf("unexpected scanned lines: %v", lines)
	}
}

func TestDownloadClipsResolveOnceAndBoundedParallelism(t *testing.T) {
	d := New("yt-dlp.exe", `C:\bin\ffmpeg.exe`)

	var resolveCalls atomic.Int32
	d.runCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		resolveCalls.Add(1)
		if name != "yt-dlp.exe" {
			t.Fatalf("expected yt-dlp.exe for resolve, got %q", name)
		}
		assertContainsFlag(t, args, "-g")
		return []byte("My: Cool Video?\nhttps://cdn.example/video.mp4\nhttps://cdn.example/audio.m4a\n"), nil
	}

	var active atomic.Int32
	var maxObserved atomic.Int32
	var mu sync.Mutex
	var invokedBins []string

	d.streamCmd = func(_ context.Context, name string, args []string, _ func(string)) error {
		cur := active.Add(1)
		for {
			prev := maxObserved.Load()
			if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		active.Add(-1)

		mu.Lock()
		invokedBins = append(invokedBins, name)
		mu.Unlock()
		assertContainsFlag(t, args, "-c")
		return nil
	}

	results, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL:            "https://youtu.be/abc",
		OutputDir:      filepath.Join("C:", "Out"),
		MaxConcurrency: 2,
		Clips: []ClipSpec{
			{Start: "00:10", End: "00:20"},
			{Start: "00:30", End: "00:40"},
			{Start: "00:50", End: "01:00"},
			{Start: "01:10", End: "01:20", Name: "custom"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolveCalls.Load() != 1 {
		t.Fatalf("expected resolve-once (1 runCmd call), got %d", resolveCalls.Load())
	}
	if maxObserved.Load() > 2 || maxObserved.Load() < 2 {
		t.Fatalf("expected max concurrency 2, observed %d", maxObserved.Load())
	}
	for i, b := range invokedBins {
		if b != `C:\bin\ffmpeg.exe` {
			t.Fatalf("clip %d expected direct ffmpeg.exe, got %q", i, b)
		}
	}
	wantFirst := filepath.Join("C:", "Out", "My- Cool Video- [00-00-10 to 00-00-20].mp4")
	if results[0].OutputPath != wantFirst {
		t.Fatalf("expected sanitized auto filename %q, got %q", wantFirst, results[0].OutputPath)
	}
	wantCustom := filepath.Join("C:", "Out", "custom.mp4")
	if results[3].OutputPath != wantCustom {
		t.Fatalf("expected custom filename %q, got %q", wantCustom, results[3].OutputPath)
	}
}

func TestDownloadClipsCancelSingleClip(t *testing.T) {
	d := New("yt-dlp.exe", `C:\bin\ffmpeg.exe`)
	d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("fallback")
	}

	c0Ctx, c0Cancel := context.WithCancel(context.Background())
	defer c0Cancel()

	d.streamCmd = func(ctx context.Context, _ string, _ []string, _ func(string)) error {
		if ctx == c0Ctx {
			c0Cancel()
			return ctx.Err()
		}
		return nil
	}

	results, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL:            "https://youtu.be/abc",
		MaxConcurrency: 2,
		Clips: []ClipSpec{
			{Start: "00:10", End: "00:20", Name: "stopped-clip"},
			{Start: "00:30", End: "00:40", Name: "kept-clip"},
		},
		ClipContext: func(idx int) context.Context {
			if idx == 0 {
				return c0Ctx
			}
			return context.Background()
		},
	})
	if err != nil {
		t.Fatalf("expected batch to complete without top-level error, got %v", err)
	}
	if !errors.Is(results[0].Err, context.Canceled) {
		t.Fatalf("expected clip 0 to have context.Canceled, got %v", results[0].Err)
	}
	if results[1].Err != nil {
		t.Fatalf("expected clip 1 to succeed, got %v", results[1].Err)
	}
}

func TestDownloadClipsRejectsDuplicateRanges(t *testing.T) {
	d := New("yt-dlp.exe", `C:\bin\ffmpeg.exe`)
	d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("fallback")
	}
	var calls atomic.Int32
	d.streamCmd = func(_ context.Context, _ string, _ []string, _ func(string)) error {
		calls.Add(1)
		return nil
	}

	results, err := d.DownloadClips(context.Background(), ClipDownloadOptions{
		URL: "https://youtu.be/abc",
		Clips: []ClipSpec{
			{Start: "00:10", End: "00:20"},
			{Start: "0:10", End: "00:00:20"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected only 1 streamCmd call (duplicate skipped), got %d", calls.Load())
	}
	if results[0].Err != nil || results[1].Err == nil {
		t.Fatalf("expected clip 0 to succeed and clip 1 to fail as duplicate, got %+v", results)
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
