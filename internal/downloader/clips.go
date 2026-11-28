package downloader

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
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

// DownloadClips extracts multiple timestamped clips from a video URL.
// Individual clip validation or download failures are recorded in ClipResult.Err
// without aborting the remaining clips in the batch.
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

	results := make([]ClipResult, len(opts.Clips))
	for i, clip := range opts.Clips {
		if err := ctx.Err(); err != nil {
			return results, err
		}

		startSec, endSec, err := ValidateClipRange(clip.Start, clip.End, opts.Duration)
		if err != nil {
			results[i] = ClipResult{Index: i, Clip: clip, Err: err}
			continue
		}

		paddedStart, paddedEnd := ApplyPadding(startSec, endSec, opts.PaddingSeconds, opts.Duration)
		args, outPath := d.buildClipArgs(opts, clip, startSec, endSec, paddedStart, paddedEnd)

		err = d.streamCmd(ctx, d.ytdlpPath, args, func(line string) {
			if opts.OnProgress == nil {
				return
			}
			if p, ok := parseProgressLine(line); ok {
				opts.OnProgress(i, p)
			}
		})
		if err != nil {
			results[i] = ClipResult{
				Index:      i,
				Clip:       clip,
				OutputPath: outPath,
				Err:        fmt.Errorf("download clip %d: %w", i+1, err),
			}
			continue
		}

		results[i] = ClipResult{
			Index:      i,
			Clip:       clip,
			OutputPath: outPath,
		}
	}

	return results, nil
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
