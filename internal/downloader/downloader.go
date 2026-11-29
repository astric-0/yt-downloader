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
		if opts.AudioOnly {
			format = "bestaudio/best"
		} else {
			format = editingFormatSelector(opts.MaxHeight)
		}
	}

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"--newline",
		"--progress",
		"--progress-template", progressTemplate,
		"-f", format,
	}
	if opts.AudioOnly {
		audioFmt := opts.AudioFormat
		if audioFmt == "" {
			audioFmt = DefaultAudioFormat
		}
		args = append(args, "-x", "--audio-format", audioFmt)
	} else {
		args = append(args, "--merge-output-format", mergeFmt)
	}
	args = append(args, "-o", filepath.Join(outputDir, tmpl))
	if d.ffmpegPath != "" {
		args = append(args, "--ffmpeg-location", d.ffmpegPath)
	}
	if opts.ForceOverwrite {
		args = append(args, "--force-overwrites")
	}
	args = append(args, opts.ExtraArgs...)
	return append(args, opts.URL)
}

// ResolveOutputPath asks yt-dlp for the exact destination path it will write.
func (d *Downloader) ResolveOutputPath(ctx context.Context, opts DownloadOptions) (string, error) {
	if strings.TrimSpace(opts.URL) == "" {
		return "", errors.New("video URL is required")
	}
	args := append(d.buildDownloadArgs(opts), "--get-filename")
	out, err := d.runCmd(ctx, d.ytdlpPath, args...)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed, nil
		}
	}
	return "", errors.New("empty filename from yt-dlp")
}

// ResolveFullVideoOutputPath returns the expected destination path for a full-video download.
func ResolveFullVideoOutputPath(opts DownloadOptions, videoTitle, videoID string) string {
	outputDir := opts.OutputDir
	if outputDir == "" {
		outputDir = "."
	}
	ext := opts.MergeFormat
	if opts.AudioOnly {
		ext = opts.AudioFormat
		if ext == "" {
			ext = DefaultAudioFormat
		}
	} else if ext == "" {
		ext = DefaultMergeFormat
	}
	if strings.TrimSpace(opts.Name) != "" {
		return filepath.Join(outputDir, SanitizeFilename(opts.Name)+"."+ext)
	}
	title := SanitizeFilename(videoTitle)
	if videoID != "" {
		return filepath.Join(outputDir, fmt.Sprintf("%s [%s].%s", title, videoID, ext))
	}
	return filepath.Join(outputDir, title+"."+ext)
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
	hideWindow(cmd)
	configureCmdCancel(cmd)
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
	hideWindow(cmd)
	configureCmdCancel(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	var stderrBuf bytes.Buffer
	var stderrMu sync.Mutex
	var lastStdout []string
	var stdoutMu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		scanLines(stdout, func(line string) {
			if !strings.HasPrefix(line, progressPrefix) && strings.TrimSpace(line) != "" {
				stdoutMu.Lock()
				lastStdout = append(lastStdout, line)
				if len(lastStdout) > 5 {
					lastStdout = lastStdout[len(lastStdout)-5:]
				}
				stdoutMu.Unlock()
			}
			if onLine != nil {
				onLine(line)
			}
		})
	}()
	go func() {
		defer wg.Done()
		scanLines(stderr, func(line string) {
			stderrMu.Lock()
			stderrBuf.WriteString(line)
			stderrBuf.WriteByte('\n')
			stderrMu.Unlock()
			if onLine != nil {
				onLine(line)
			}
		})
	}()

	wg.Wait()
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderrBuf.String())
		if msg == "" {
			msg = strings.TrimSpace(strings.Join(lastStdout, " | "))
		}
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func scanLines(r io.Reader, onLine func(string)) {
	scanner := bufio.NewScanner(r)
	scanner.Split(splitLinesOrCR)
	for scanner.Scan() {
		if onLine != nil {
			onLine(scanner.Text())
		}
	}
}

func splitLinesOrCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i, b := range data {
		if b == '\n' || b == '\r' {
			adv := i + 1
			if b == '\r' && i+1 < len(data) && data[i+1] == '\n' {
				adv = i + 2
			}
			return adv, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
