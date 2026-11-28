package downloader

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// ParseTimestamp parses a "HH:MM:SS" or "MM:SS" timestamp (with optional
// fractional seconds) into total seconds.
func ParseTimestamp(s string) (float64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, errors.New("timestamp cannot be empty")
	}

	parts := strings.Split(raw, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, fmt.Errorf("invalid timestamp %q: expected MM:SS or HH:MM:SS", s)
	}
	for _, p := range parts {
		if p == "" || strings.ContainsAny(p, "+- \t") {
			return 0, fmt.Errorf("invalid timestamp %q", s)
		}
	}

	var hours int
	var minIdx int
	if len(parts) == 3 {
		h, err := strconv.Atoi(parts[0])
		if err != nil || h < 0 {
			return 0, fmt.Errorf("invalid hours in timestamp %q", s)
		}
		hours = h
		minIdx = 1
	}

	minutes, err := strconv.Atoi(parts[minIdx])
	if err != nil || minutes < 0 || (len(parts) == 3 && minutes >= 60) {
		return 0, fmt.Errorf("invalid minutes in timestamp %q", s)
	}

	seconds, err := strconv.ParseFloat(parts[minIdx+1], 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds >= 60 {
		return 0, fmt.Errorf("invalid seconds in timestamp %q", s)
	}

	return float64(hours)*3600 + float64(minutes)*60 + seconds, nil
}

// ValidateClipRange parses startStr and endStr, enforces end > start, and
// checks bounds against videoDuration when videoDuration > 0.
func ValidateClipRange(startStr, endStr string, videoDuration float64) (float64, float64, error) {
	startSec, err := ParseTimestamp(startStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid start timestamp: %w", err)
	}
	endSec, err := ParseTimestamp(endStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid end timestamp: %w", err)
	}
	if endSec <= startSec {
		return 0, 0, fmt.Errorf("end timestamp (%s) must be after start timestamp (%s)", endStr, startStr)
	}
	if videoDuration > 0 && endSec > videoDuration {
		return 0, 0, fmt.Errorf("end timestamp (%s) exceeds video duration (%.2fs)", endStr, videoDuration)
	}
	return startSec, endSec, nil
}

// ApplyPadding expands [startSec, endSec] by paddingSec on both sides,
// clamping start to 0 and end to videoDuration (when videoDuration > 0).
func ApplyPadding(startSec, endSec, paddingSec, videoDuration float64) (float64, float64) {
	if paddingSec <= 0 {
		return startSec, endSec
	}
	paddedStart := math.Max(0, startSec-paddingSec)
	paddedEnd := endSec + paddingSec
	if videoDuration > 0 && paddedEnd > videoDuration {
		paddedEnd = videoDuration
	}
	return paddedStart, paddedEnd
}

// SanitizeFilename replaces Windows-forbidden filename characters and trims
// trailing spaces or dots so the result is safe on Windows filesystems.
func SanitizeFilename(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range strings.TrimSpace(name) {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('-')
		} else {
			b.WriteRune(r)
		}
	}
	cleaned := strings.TrimRight(b.String(), " .")
	cleaned = strings.TrimLeft(cleaned, " ")
	if cleaned == "" {
		return "clip"
	}
	return cleaned
}

const defaultClipConcurrency = 3

type resolvedStream struct {
	title    string
	videoURL string
	audioURL string
}

// DownloadClips extracts multiple timestamped clips from a video URL using
// resolve-once stream URLs and bounded parallelism. Individual clip validation
// or download failures are recorded in ClipResult.Err without aborting other clips.
func (d *Downloader) DownloadClips(ctx context.Context, opts ClipDownloadOptions) ([]ClipResult, error) {
	if strings.TrimSpace(opts.URL) == "" {
		return nil, errors.New("video URL is required")
	}
	if len(opts.Clips) == 0 {
		return nil, errors.New("at least one clip is required")
	}
	if opts.PaddingSeconds < 0 {
		return nil, errors.New("padding seconds cannot be negative")
	}

	type rangeKey struct {
		start float64
		end   float64
	}
	seenRanges := make(map[rangeKey]int, len(opts.Clips))
	dupErrors := make(map[int]error)
	hasValidClip := false
	for i, c := range opts.Clips {
		if c.Skip {
			continue
		}
		startSec, endSec, err := ValidateClipRange(c.Start, c.End, opts.Duration)
		if err != nil {
			continue
		}
		key := rangeKey{start: startSec, end: endSec}
		if firstIdx, exists := seenRanges[key]; exists {
			dupErrors[i] = fmt.Errorf("duplicate timestamp range (same as clip %d)", firstIdx+1)
			continue
		}
		seenRanges[key] = i
		hasValidClip = true
	}

	var resolved *resolvedStream
	if hasValidClip {
		resolved, _ = d.resolveClipStreams(ctx, opts)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	concurrency := opts.MaxConcurrency
	if concurrency <= 0 {
		concurrency = defaultClipConcurrency
	}
	if concurrency > len(opts.Clips) {
		concurrency = len(opts.Clips)
	}

	results := make([]ClipResult, len(opts.Clips))
	jobs := make(chan int, len(opts.Clips))
	for i := range opts.Clips {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					results[i] = ClipResult{Index: i, Clip: opts.Clips[i], Err: ctx.Err()}
					continue
				}
				if dupErr, isDup := dupErrors[i]; isDup {
					results[i] = ClipResult{Index: i, Clip: opts.Clips[i], Err: dupErr}
					continue
				}
				results[i] = d.downloadSingleClip(ctx, opts, i, opts.Clips[i], resolved)
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, nil
}

func (d *Downloader) downloadSingleClip(
	ctx context.Context,
	opts ClipDownloadOptions,
	idx int,
	clip ClipSpec,
	resolved *resolvedStream,
) ClipResult {
	if clip.Skip {
		if opts.OnProgress != nil {
			opts.OnProgress(idx, Progress{Status: "skipped", Percent: 0})
		}
		return ClipResult{Index: idx, Clip: clip}
	}

	startSec, endSec, err := ValidateClipRange(clip.Start, clip.End, opts.Duration)
	if err != nil {
		return ClipResult{Index: idx, Clip: clip, Err: err}
	}

	paddedStart, paddedEnd := ApplyPadding(startSec, endSec, opts.PaddingSeconds, opts.Duration)
	clipDuration := paddedEnd - paddedStart

	var bin string
	var args []string
	var outPath string
	if resolved != nil && d.canUseDirectFFmpeg(opts, clip, resolved) {
		bin = d.ffmpegBinary()
		args, outPath = d.buildFFmpegClipArgs(opts, clip, resolved, startSec, endSec, paddedStart, paddedEnd)
	} else {
		bin = d.ytdlpPath
		args, outPath = d.buildClipArgs(opts, clip, startSec, endSec, paddedStart, paddedEnd)
	}

	if opts.OnClipStart != nil {
		opts.OnClipStart(idx, outPath)
	}

	if opts.OnProgress != nil {
		opts.OnProgress(idx, Progress{Status: "starting", Percent: 0})
	}

	clipCtx := ctx
	if opts.ClipContext != nil {
		if customCtx := opts.ClipContext(idx); customCtx != nil {
			clipCtx = customCtx
		}
	}

	err = d.streamCmd(clipCtx, bin, args, func(line string) {
		if opts.OnProgress == nil {
			return
		}
		if p, ok := parseClipProgressLine(line, clipDuration); ok {
			opts.OnProgress(idx, p)
		}
	})
	if err != nil {
		if errors.Is(clipCtx.Err(), context.Canceled) && ctx.Err() == nil {
			if opts.OnProgress != nil {
				opts.OnProgress(idx, Progress{Status: "stopped", Percent: 0})
			}
			return ClipResult{
				Index:      idx,
				Clip:       clip,
				OutputPath: outPath,
				Err:        context.Canceled,
			}
		}
		return ClipResult{
			Index:      idx,
			Clip:       clip,
			OutputPath: outPath,
			Err:        fmt.Errorf("download clip %d: %w", idx+1, err),
		}
	}

	if opts.OnProgress != nil {
		opts.OnProgress(idx, Progress{Status: "finished", Percent: 100})
	}

	return ClipResult{
		Index:      idx,
		Clip:       clip,
		OutputPath: outPath,
	}
}

func (d *Downloader) ffmpegBinary() string {
	if d.ffmpegPath != "" {
		return d.ffmpegPath
	}
	return "ffmpeg"
}

func (d *Downloader) resolveClipStreams(ctx context.Context, opts ClipDownloadOptions) (*resolvedStream, bool) {
	if len(opts.ExtraArgs) > 0 {
		return nil, false
	}

	format := opts.Format
	if opts.AudioOnly {
		format = "bestaudio/best"
	} else if format == "" {
		format = editingFormatSelector(opts.MaxHeight)
	}

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"--print", "%(title)s",
		"-g",
		"-f", format,
		opts.URL,
	}
	out, err := d.runCmd(ctx, d.ytdlpPath, args...)
	if err != nil {
		return nil, false
	}

	var lines []string
	for _, raw := range strings.Split(string(out), "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) < 2 || len(lines) > 3 {
		return nil, false
	}

	res := &resolvedStream{title: lines[0]}
	urls := lines[1:]
	if len(urls) == 1 {
		if opts.AudioOnly {
			res.audioURL = urls[0]
		} else {
			res.videoURL = urls[0]
		}
	} else {
		res.videoURL = urls[0]
		res.audioURL = urls[1]
	}
	return res, true
}

func (d *Downloader) canUseDirectFFmpeg(opts ClipDownloadOptions, clip ClipSpec, resolved *resolvedStream) bool {
	if resolved == nil {
		return false
	}
	audioOnly := opts.AudioOnly || clip.AudioOnly
	if audioOnly {
		return resolved.audioURL != "" || resolved.videoURL != ""
	}
	return resolved.videoURL != ""
}

// ResolveClipOutputPath returns the expected destination path for a clip.
func ResolveClipOutputPath(
	opts ClipDownloadOptions,
	clip ClipSpec,
	videoTitle string,
	origStart, origEnd float64,
) string {
	outputDir := clip.OutputDir
	if outputDir == "" {
		outputDir = opts.OutputDir
	}
	if outputDir == "" {
		outputDir = "."
	}

	audioOnly := opts.AudioOnly || clip.AudioOnly
	ext := opts.MergeFormat
	if ext == "" {
		ext = DefaultMergeFormat
	}
	if audioOnly {
		ext = clip.AudioFormat
		if ext == "" {
			ext = opts.AudioFormat
		}
		if ext == "" {
			ext = DefaultAudioFormat
		}
	}

	var filename string
	if strings.TrimSpace(clip.Name) != "" {
		filename = SanitizeFilename(clip.Name) + "." + ext
	} else {
		title := SanitizeFilename(videoTitle)
		filename = fmt.Sprintf(
			"%s [%s to %s].%s",
			title,
			formatFilenameTimestamp(origStart),
			formatFilenameTimestamp(origEnd),
			ext,
		)
	}
	return filepath.Join(outputDir, filename)
}

func (d *Downloader) buildFFmpegClipArgs(
	opts ClipDownloadOptions,
	clip ClipSpec,
	resolved *resolvedStream,
	origStart, origEnd, paddedStart, paddedEnd float64,
) ([]string, string) {
	outputPath := ResolveClipOutputPath(opts, clip, resolved.title, origStart, origEnd)
	audioOnly := opts.AudioOnly || clip.AudioOnly

	startStr := formatSectionTimestamp(paddedStart)
	durStr := formatSectionTimestamp(paddedEnd - paddedStart)

	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-stats",
		"-y",
	}

	if audioOnly {
		audioSrc := resolved.audioURL
		if audioSrc == "" {
			audioSrc = resolved.videoURL
		}
		args = append(args, "-ss", startStr, "-t", durStr, "-i", audioSrc, "-vn")
	} else if resolved.audioURL != "" {
		args = append(args,
			"-ss", startStr, "-t", durStr, "-i", resolved.videoURL,
			"-ss", startStr, "-t", durStr, "-i", resolved.audioURL,
			"-map", "0:v:0", "-map", "1:a:0",
		)
		if !opts.ForceKeyframes {
			args = append(args, "-c", "copy")
		}
	} else {
		args = append(args, "-ss", startStr, "-t", durStr, "-i", resolved.videoURL)
		if !opts.ForceKeyframes {
			args = append(args, "-c", "copy")
		}
	}

	return append(args, outputPath), outputPath
}

func (d *Downloader) buildClipArgs(
	opts ClipDownloadOptions,
	clip ClipSpec,
	origStart, origEnd, paddedStart, paddedEnd float64,
) ([]string, string) {
	outputDir := clip.OutputDir
	if outputDir == "" {
		outputDir = opts.OutputDir
	}
	if outputDir == "" {
		outputDir = "."
	}

	tmpl := clipOutputTemplate(clip, origStart, origEnd)
	outputPath := filepath.Join(outputDir, tmpl)
	section := fmt.Sprintf("*%s-%s", formatSectionTimestamp(paddedStart), formatSectionTimestamp(paddedEnd))

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"--newline",
		"--progress",
		"--progress-template", progressTemplate,
		"--download-sections", section,
	}
	if opts.ForceKeyframes {
		args = append(args, "--force-keyframes-at-cuts")
	}

	audioOnly := opts.AudioOnly || clip.AudioOnly
	if audioOnly {
		audioFmt := clip.AudioFormat
		if audioFmt == "" {
			audioFmt = opts.AudioFormat
		}
		if audioFmt == "" {
			audioFmt = DefaultAudioFormat
		}
		args = append(args, "-f", "bestaudio/best", "-x", "--audio-format", audioFmt)
	} else {
		format := opts.Format
		if format == "" {
			format = editingFormatSelector(opts.MaxHeight)
		}
		mergeFmt := opts.MergeFormat
		if mergeFmt == "" {
			mergeFmt = DefaultMergeFormat
		}
		args = append(args, "-f", format, "--merge-output-format", mergeFmt)
	}

	args = append(args, "-o", outputPath)
	if opts.ForceOverwrite {
		args = append(args, "--force-overwrites")
	}
	if d.ffmpegPath != "" {
		args = append(args, "--ffmpeg-location", d.ffmpegPath)
	}
	args = append(args, opts.ExtraArgs...)
	return append(args, opts.URL), outputPath
}

func clipOutputTemplate(clip ClipSpec, startSec, endSec float64) string {
	if strings.TrimSpace(clip.Name) != "" {
		return SanitizeFilename(clip.Name) + ".%(ext)s"
	}
	return fmt.Sprintf(
		"%%(title)s [%s to %s].%%(ext)s",
		formatFilenameTimestamp(startSec),
		formatFilenameTimestamp(endSec),
	)
}

func formatFilenameTimestamp(seconds float64) string {
	total := int(math.Round(seconds))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%02d-%02d-%02d", h, m, s)
}

func formatSectionTimestamp(seconds float64) string {
	millis := int(math.Round(seconds * 1000))
	totalSec := millis / 1000
	remMs := millis % 1000
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	if remMs == 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	frac := strings.TrimRight(fmt.Sprintf("%03d", remMs), "0")
	return fmt.Sprintf("%02d:%02d:%02d.%s", h, m, s, frac)
}

func parseClipProgressLine(line string, clipDuration float64) (Progress, bool) {
	if p, ok := parseProgressLine(line); ok {
		return p, true
	}
	return parseFFmpegProgressLine(line, clipDuration)
}

func parseFFmpegProgressLine(line string, clipDuration float64) (Progress, bool) {
	idx := strings.Index(line, "time=")
	if idx == -1 {
		return Progress{}, false
	}
	rest := strings.TrimSpace(line[idx+len("time="):])
	timeToken := rest
	if sp := strings.IndexAny(rest, " \t"); sp != -1 {
		timeToken = rest[:sp]
	}
	elapsed, err := ParseTimestamp(timeToken)
	if err != nil {
		return Progress{}, false
	}

	var pct float64
	if clipDuration > 0 {
		pct = math.Min(99.9, math.Max(0, (elapsed/clipDuration)*100))
	}

	var speed string
	if sIdx := strings.Index(line, "speed="); sIdx != -1 {
		sRest := strings.TrimSpace(line[sIdx+len("speed="):])
		if sp := strings.IndexAny(sRest, " \t"); sp != -1 {
			speed = sRest[:sp]
		} else {
			speed = sRest
		}
	}

	return Progress{
		Status:  "downloading",
		Percent: pct,
		Speed:   speed,
	}, true
}
