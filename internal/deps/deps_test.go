package deps

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeFileInfo struct {
	name  string
	isDir bool
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0o755 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

func TestCheckAllAvailableFromPATH(t *testing.T) {
	env := checkEnv{
		goos: "windows",
		stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
		lookPath: func(name string) (string, error) {
			return filepath.Join(`C:\Tools`, name+".exe"), nil
		},
		runCmd: func(path string, args ...string) (string, error) {
			if strings.Contains(path, "yt-dlp") {
				return "2025.02.19\r\n", nil
			}
			return "ffmpeg version 7.1-essentials_build-www.gyan.dev Copyright (c) 2000-2024\r\nbuilt with gcc\r\n", nil
		},
	}

	report := checkWith(env)
	if !report.AllAvailable() {
		t.Fatalf("expected AllAvailable() to be true, missing: %+v", report.Missing())
	}
	if report.YTDLP.Version != "2025.02.19" {
		t.Errorf("got yt-dlp version %q, want %q", report.YTDLP.Version, "2025.02.19")
	}
	if report.FFmpeg.Version != "7.1-essentials_build-www.gyan.dev" {
		t.Errorf("got ffmpeg version %q, want %q", report.FFmpeg.Version, "7.1-essentials_build-www.gyan.dev")
	}
	if got := report.FormatMissing(); got != "" {
		t.Errorf("expected empty FormatMissing(), got %q", got)
	}
}

func TestCheckLocalBinTakesPrecedence(t *testing.T) {
	lookPathCalled := false
	env := checkEnv{
		goos: "windows",
		stat: func(p string) (os.FileInfo, error) {
			if p == filepath.Join("bin", "yt-dlp.exe") || p == filepath.Join("bin", "ffmpeg.exe") {
				return fakeFileInfo{name: filepath.Base(p)}, nil
			}
			return nil, os.ErrNotExist
		},
		lookPath: func(name string) (string, error) {
			lookPathCalled = true
			return "", errors.New("should not be called")
		},
		runCmd: func(path string, args ...string) (string, error) {
			if strings.Contains(path, "yt-dlp") {
				return "2025.01.01\n", nil
			}
			return "ffmpeg version 7.0\n", nil
		},
	}

	report := checkWith(env)
	if !report.AllAvailable() {
		t.Fatalf("expected AllAvailable() to be true")
	}
	if lookPathCalled {
		t.Errorf("expected local .\\bin\\ to take precedence over PATH")
	}
	if !strings.HasSuffix(report.YTDLP.Path, filepath.Join("bin", "yt-dlp.exe")) {
		t.Errorf("expected yt-dlp path in bin/, got %q", report.YTDLP.Path)
	}
}

func TestCheckMissingDependencyReturnsWingetHint(t *testing.T) {
	env := checkEnv{
		goos: "windows",
		stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
		lookPath: func(name string) (string, error) {
			if name == "yt-dlp" {
				return `C:\Tools\yt-dlp.exe`, nil
			}
			return "", errors.New("not found")
		},
		runCmd: func(path string, args ...string) (string, error) {
			return "2025.02.19\n", nil
		},
	}

	report := checkWith(env)
	if report.AllAvailable() {
		t.Fatalf("expected AllAvailable() to be false when ffmpeg is missing")
	}
	missing := report.Missing()
	if len(missing) != 1 || missing[0].Name != "ffmpeg" {
		t.Fatalf("expected only ffmpeg missing, got %+v", missing)
	}
	if missing[0].InstallHint != "winget install Gyan.FFmpeg" {
		t.Errorf("unexpected install hint: %q", missing[0].InstallHint)
	}
	formatted := report.FormatMissing()
	if !strings.Contains(formatted, "winget install Gyan.FFmpeg") {
		t.Errorf("FormatMissing() missing winget hint: %q", formatted)
	}
	if strings.Contains(formatted, "winget install yt-dlp.yt-dlp") {
		t.Errorf("FormatMissing() should not include available yt-dlp: %q", formatted)
	}
}

func TestCheckVersionCommandFailure(t *testing.T) {
	env := checkEnv{
		goos: "windows",
		stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
		lookPath: func(name string) (string, error) {
			return filepath.Join(`C:\Tools`, name+".exe"), nil
		},
		runCmd: func(path string, args ...string) (string, error) {
			if strings.Contains(path, "yt-dlp") {
				return "", errors.New("exit status 1")
			}
			return "ffmpeg version 7.1\n", nil
		},
	}

	report := checkWith(env)
	if report.AllAvailable() {
		t.Fatalf("expected AllAvailable() to be false on version command error")
	}
	if report.YTDLP.Available || report.YTDLP.Err == nil {
		t.Errorf("expected yt-dlp to be unavailable with error, got %+v", report.YTDLP)
	}
	if !report.FFmpeg.Available {
		t.Errorf("expected ffmpeg to be available, got %+v", report.FFmpeg)
	}
}
