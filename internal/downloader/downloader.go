// Package downloader wraps yt-dlp for video metadata inspection and downloads.
package downloader

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/astric-0/yt-downloader/internal/deps"
)

const progressTemplate = "download:" + progressPrefix +
	"%(progress.status)s|%(progress._percent_str)s|%(progress._downloaded_bytes_str)s|" +
	"%(progress._total_bytes_str)s|%(progress._speed_str)s|%(progress._eta_str)s"

// Downloader executes yt-dlp commands using configured binary paths.
type Downloader struct {
	ytdlpPath  string
	ffmpegPath string
	runCmd     func(ctx context.Context, name string, args ...string) ([]byte, error)
	streamCmd  func(ctx context.Context, name string, args []string, onLine func(string)) error
}

// New creates a Downloader with explicit yt-dlp and ffmpeg binary paths.
// If ytdlpPath is empty, "yt-dlp" is resolved from PATH at execution time.
func New(ytdlpPath, ffmpegPath string) *Downloader {
	if ytdlpPath == "" {
		ytdlpPath = "yt-dlp"
	}
	return &Downloader{
		ytdlpPath:  ytdlpPath,
		ffmpegPath: ffmpegPath,
		runCmd:     defaultRunCmd,
		streamCmd:  defaultStreamCmd,
	}
}

// NewFromReport creates a Downloader using binary paths from a deps.Report.
func NewFromReport(r deps.Report) *Downloader {
	return New(r.YTDLP.Path, r.FFmpeg.Path)
}

// FetchMetadata inspects a video URL with yt-dlp --dump-json and returns its metadata.
func (d *Downloader) FetchMetadata(ctx context.Context, url string) (*VideoInfo, error) {
	if strings.TrimSpace(url) == "" {
		return nil, errors.New("video URL is required")
	}

	args := d.buildMetadataArgs(url)
	out, err := d.runCmd(ctx, d.ytdlpPath, args...)
	if err != nil {
		return nil, fmt.Errorf("fetch metadata: %w", err)
	}

	return ParseMetadata(out)
}

// Download downloads a video according to opts, streaming progress updates if OnProgress is set.
func (d *Downloader) Download(ctx context.Context, opts DownloadOptions) error {
	if strings.TrimSpace(opts.URL) == "" {
		return errors.New("video URL is required")
	}

	args := d.buildDownloadArgs(opts)
	err := d.streamCmd(ctx, d.ytdlpPath, args, func(line string) {
		if opts.OnProgress == nil {
			return
		}
		if p, ok := parseProgressLine(line); ok {
			opts.OnProgress(p)
		}
	})
	if err != nil {
		return fmt.Errorf("download video: %w", err)
	}
	return nil
}

// ParseMetadata unmarshals raw JSON output from yt-dlp --dump-json.
func ParseMetadata(data []byte) (*VideoInfo, error) {
	var info VideoInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("parse yt-dlp metadata: %w", err)
	}
	return &info, nil
}

func (d *Downloader) buildMetadataArgs(url string) []string {
	args := []string{
		"--dump-json",
		"--no-playlist",
		"--no-warnings",
	}
	if d.ffmpegPath != "" {
		args = append(args, "--ffmpeg-location", d.ffmpegPath)
	}
	return append(args, url)
}

func (d *Downloader) buildDownloadArgs(opts DownloadOptions) []string {
	outputDir := opts.OutputDir
	if outputDir == "" {
		outputDir = "."
	}
	tmpl := opts.OutputTemplate
	if tmpl == "" {
		if strings.TrimSpace(opts.Name) != "" {
			tmpl = SanitizeFilename(opts.Name) + ".%(ext)s"
		} else {
			tmpl = DefaultOutputTemplate
		}
	}
	mergeFmt := opts.MergeFormat
	if mergeFmt == "" {
		mergeFmt = DefaultMergeFormat
	}
	format := opts.Format
	if format == "" {
		format = editingFormatSelector(opts.MaxHeight)
	}

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"--newline",
		"--progress",
		"--progress-template", progressTemplate,
		"-f", format,
		"--merge-output-format", mergeFmt,
		"-o", filepath.Join(outputDir, tmpl),
	}
	if d.ffmpegPath != "" {
		args = append(args, "--ffmpeg-location", d.ffmpegPath)
	}
	args = append(args, opts.ExtraArgs...)
	return append(args, opts.URL)
}

func editingFormatSelector(maxHeight int) string {
	if maxHeight > 0 {
		return fmt.Sprintf(
			"bv*[height<=%d][vcodec^=avc1]+ba[acodec^=mp4a]/b[height<=%d][ext=mp4]/bv*[height<=%d]+ba/b[height<=%d]/b",
			maxHeight, maxHeight, maxHeight, maxHeight,
		)
	}
	return "bv*[vcodec^=avc1]+ba[acodec^=mp4a]/b[ext=mp4]/bv*+ba/b"
}

func parseProgressLine(line string) (Progress, bool) {
	if !strings.HasPrefix(line, progressPrefix) {
		return Progress{}, false
	}
	parts := strings.Split(strings.TrimPrefix(line, progressPrefix), "|")
	if len(parts) < 6 {
		return Progress{}, false
	}

	pctStr := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(parts[1]), "%"))
	pct, _ := strconv.ParseFloat(pctStr, 64)

	return Progress{
		Status:     strings.TrimSpace(parts[0]),
		Percent:    pct,
		Downloaded: strings.TrimSpace(parts[2]),
		Total:      strings.TrimSpace(parts[3]),
		Speed:      strings.TrimSpace(parts[4]),
		ETA:        strings.TrimSpace(parts[5]),
	}, true
}

func defaultRunCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func defaultStreamCmd(ctx context.Context, name string, args []string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanLines(stdout, onLine)
	}()

	wg.Wait()
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func scanLines(r io.Reader, onLine func(string)) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		if onLine != nil {
			onLine(scanner.Text())
		}
	}
}
