# YT Downloader (`ytd`)

A PowerShell-friendly CLI/TUI tool for downloading YouTube videos and extracting multiple timestamped clips—built for content creators who need their own footage without downloading entire multi-hour livestreams.

## Features (Planned)

- **Interactive TUI:** Guided menus and prompts in PowerShell so non-technical users can use it without memorizing CLI flags.
- **Multi-Clip Extraction:** Download multiple short clips from a single video or livestream using timestamp ranges (`HH:MM:SS - HH:MM:SS`), fetching only the requested segments instead of the whole stream.
- **Full Video / Channel Downloads:** Download individual videos, playlists, or channel uploads in editing-friendly formats.
- **Dependency Check:** Verifies `yt-dlp` and `ffmpeg` availability on startup.

## Tech Stack

- **Language:** Go (`go1.27+`)
- **TUI:** Charm (`bubbletea` / `huh` / `lipgloss`) *(to be added in UI block)*
- **Download Engine:** [`yt-dlp`](https://github.com/yt-dlp/yt-dlp)
- **Media Processing:** [`ffmpeg`](https://ffmpeg.org/) (merging streams & cutting timestamped segments)

## Project Structure

```text
yt-downloader/
├── cmd/
│   └── ytd/
│       └── main.go          # CLI/TUI entry point
├── internal/
│   ├── deps/                # yt-dlp & ffmpeg discovery/checks
│   ├── downloader/          # yt-dlp wrapper & clip-section logic
│   └── tui/                 # Interactive terminal UI screens
├── .gitignore
├── go.mod
└── README.md
```

## Prerequisites

- [Go](https://go.dev/) (only required to build from source)
- [`yt-dlp`](https://github.com/yt-dlp/yt-dlp)
- [`ffmpeg`](https://ffmpeg.org/)

On Windows:

```powershell
winget install GoLang.Go
winget install yt-dlp.yt-dlp
winget install Gyan.FFmpeg
```

## Quick Start

```powershell
# Run directly
go run ./cmd/ytd

# Build standalone executable
go build -o ytd.exe ./cmd/ytd
```
