package main

import (
	"fmt"
	"os"

	"github.com/astric-0/yt-downloader/internal/deps"
)

func main() {
	report := deps.Check()
	if !report.AllAvailable() {
		fmt.Fprintln(os.Stderr, report.FormatMissing())
		os.Exit(1)
	}

	fmt.Printf("yt-dlp %s (%s)\n", report.YTDLP.Version, report.YTDLP.Path)
	fmt.Printf("ffmpeg %s (%s)\n", report.FFmpeg.Version, report.FFmpeg.Path)
}
