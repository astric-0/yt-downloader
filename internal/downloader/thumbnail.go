package downloader

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// NormalizeThumbnailFormat validates and normalizes a thumbnail target format.
// Empty, "original", and "none" map to "" (keep source format without converting).
func NormalizeThumbnailFormat(format string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(format))
	switch norm {
	case "", "original", "none":
		return "", nil
	case "jpg", "jpeg":
		return "jpg", nil
	case "png", "webp":
		return norm, nil
	default:
		return "", fmt.Errorf("unsupported thumbnail format %q (expected original, jpg, png, or webp)", format)
	}
}

// DownloadThumbnail downloads the best available thumbnail for a single video URL.
func (d *Downloader) DownloadThumbnail(ctx context.Context, opts ThumbnailOptions) (ThumbnailResult, error) {
	args, normFmt, err := d.buildThumbnailArgs(opts)
	if err != nil {
		return ThumbnailResult{}, err
	}

	out, err := d.runCmd(ctx, d.ytdlpPath, args...)
	if err != nil {
		return ThumbnailResult{}, fmt.Errorf("download thumbnail: %w", err)
	}

	outputPath := parseThumbnailOutputPath(string(out), normFmt)
	var filename string
	if outputPath != "" {
		filename = filepath.Base(outputPath)
	}
	return ThumbnailResult{
		OutputPath: outputPath,
		Filename:   filename,
	}, nil
}

func (d *Downloader) buildThumbnailArgs(opts ThumbnailOptions) ([]string, string, error) {
	if strings.TrimSpace(opts.URL) == "" {
		return nil, "", errors.New("video URL is required")
	}
	normFmt, err := NormalizeThumbnailFormat(opts.Format)
	if err != nil {
		return nil, "", err
	}

	outputDir := strings.TrimSpace(opts.OutputDir)
	if outputDir == "" {
		outputDir = "."
	}

	args := []string{
		"--write-thumbnail",
		"--skip-download",
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"-o", filepath.Join(outputDir, DefaultOutputTemplate),
	}
	if d.ffmpegPath != "" {
		args = append(args, "--ffmpeg-location", d.ffmpegPath)
	}
	if normFmt != "" {
		args = append(args, "--convert-thumbnails", normFmt)
	}
	return append(args, opts.URL), normFmt, nil
}

func parseThumbnailOutputPath(stdout, targetFormat string) string {
	var writtenPath string
	var convertedPath string

	for _, rawLine := range strings.Split(stdout, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		if idx := strings.Index(line, "Writing video thumbnail "); idx != -1 {
			if toIdx := strings.Index(line[idx:], " to: "); toIdx != -1 {
				candidate := strings.TrimSpace(line[idx+toIdx+len(" to: "):])
				if candidate != "" {
					writtenPath = candidate
				}
			}
		}

		if strings.Contains(line, "[ThumbnailsConvertor] Converting thumbnail \"") {
			if src := extractQuotedPath(line); src != "" && targetFormat != "" {
				ext := filepath.Ext(src)
				convertedPath = strings.TrimSuffix(src, ext) + "." + targetFormat
			}
		} else if strings.Contains(line, "[ThumbnailsConvertor] Not converting thumbnail \"") {
			if src := extractQuotedPath(line); src != "" {
				convertedPath = src
			}
		}
	}

	if convertedPath != "" {
		return convertedPath
	}
	return writtenPath
}

func extractQuotedPath(line string) string {
	start := strings.IndexByte(line, '"')
	if start == -1 {
		return ""
	}
	rest := line[start+1:]
	end := strings.IndexByte(rest, '"')
	if end == -1 {
		return ""
	}
	return rest[:end]
}
