# YT Downloader (`ytd`)

A Windows desktop app for downloading YouTube videos and extracting multiple timestamped clips—built for content creators who need their own footage without downloading entire multi-hour livestreams.

## Features (Planned)

- **Desktop GUI (Wails):** Friendly mouse-and-keyboard desktop interface with native folder picker so non-technical users never need to touch a terminal or CLI flags.
- **Multi-Clip Extraction:** Download multiple short clips from a single video or livestream using timestamp ranges (`HH:MM:SS - HH:MM:SS`), fetching only the requested segments instead of the whole stream.
- **Full Video Downloads:** Download individual videos in editing-friendly formats (MP4 H.264/AAC, or WAV/MP3 for audio clips) with optional custom naming.
- **Dependency Check:** Verifies `yt-dlp` and `ffmpeg` availability on startup.

## Download (Pre-built Windows `.exe`)

If you don't want to build from source, grab the latest versioned executable from the [`releases/`](releases/) folder:

- **Latest (`v0.1.0`):** [`releases/ytd-v0.1.0-windows-amd64.exe`](releases/ytd-v0.1.0-windows-amd64.exe)

> **Note:** Make sure [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) and [`ffmpeg`](https://ffmpeg.org/) are installed (via `winget` below) or placed in a `bin\` folder next to the `.exe`.

## Tech Stack

- **Language:** Go (`go1.27+`)
- **Desktop GUI:** [Wails](https://wails.io/) (Go backend + WebView2 frontend)
- **Download Engine:** [`yt-dlp`](https://github.com/yt-dlp/yt-dlp)
- **Media Processing:** [`ffmpeg`](https://ffmpeg.org/) (merging streams & cutting timestamped segments)

## Project Structure

```text
yt-downloader/
├── cmd/
│   └── ytd/
│       └── main.go          # CLI dependency check entry point
├── frontend/                # Desktop GUI (HTML/CSS/JS)
├── internal/
│   ├── app/                 # Wails application bindings & conflict/cleanup logic
│   ├── deps/                # yt-dlp & ffmpeg discovery/checks
│   └── downloader/          # yt-dlp/ffmpeg wrapper, clip extraction & naming logic
├── releases/                # Versioned pre-built Windows executables
├── main.go                  # Wails desktop app entry point
├── wails.json               # Wails project configuration
├── .gitignore
├── go.mod
└── README.md
```

## Prerequisites

- [Go](https://go.dev/) (only required to build from source)
- [Wails CLI](https://wails.io/docs/gettingstarted/installation) & [Node.js](https://nodejs.org/) (for building the desktop GUI from source)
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
# Run Go unit tests
go test ./...

# Run desktop app in dev mode
wails dev

# Build standalone executable
wails build

# Publish a versioned release binary
Copy-Item build\bin\ytd.exe releases\ytd-v0.1.0-windows-amd64.exe
```
