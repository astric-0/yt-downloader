// Package deps checks for required external binaries (yt-dlp and ffmpeg).
package deps

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// BinaryStatus holds the availability, path, version, and install hint for a dependency.
type BinaryStatus struct {
	Name        string
	Available   bool
	Path        string
	Version     string
	InstallHint string
	Err         error
}

// Report summarizes the status of all required external dependencies.
type Report struct {
	YTDLP  BinaryStatus
	FFmpeg BinaryStatus
}

// AllAvailable reports whether every required dependency is available.
func (r Report) AllAvailable() bool {
	return r.YTDLP.Available && r.FFmpeg.Available
}

// Missing returns the statuses of any dependencies that are not available.
func (r Report) Missing() []BinaryStatus {
	var missing []BinaryStatus
	for _, s := range []BinaryStatus{r.YTDLP, r.FFmpeg} {
		if !s.Available {
			missing = append(missing, s)
		}
	}
	return missing
}

// FormatMissing returns a human-readable message with winget install instructions
// for any missing dependencies, or an empty string if all are available.
func (r Report) FormatMissing() string {
	missing := r.Missing()
	if len(missing) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Missing required dependencies:\n")
	for _, m := range missing {
		fmt.Fprintf(&b, "  - %s: %v\n", m.Name, m.Err)
		fmt.Fprintf(&b, "    Install with: %s\n", m.InstallHint)
	}
	b.WriteString("\nAlternatively, place yt-dlp.exe and ffmpeg.exe in .\\bin\\")
	return b.String()
}

type binarySpec struct {
	name        string
	versionArgs []string
	wingetID    string
	parseVer    func(output string) string
}

var (
	ytdlpSpec = binarySpec{
		name:        "yt-dlp",
		versionArgs: []string{"--version"},
		wingetID:    "yt-dlp.yt-dlp",
		parseVer:    firstLine,
	}
	ffmpegSpec = binarySpec{
		name:        "ffmpeg",
		versionArgs: []string{"-version"},
		wingetID:    "Gyan.FFmpeg",
		parseVer:    parseFFmpegVersion,
	}
)

type checkEnv struct {
	goos     string
	stat     func(string) (os.FileInfo, error)
	lookPath func(string) (string, error)
	runCmd   func(path string, args ...string) (string, error)
}

func defaultEnv() checkEnv {
	return checkEnv{
		goos:     runtime.GOOS,
		stat:     os.Stat,
		lookPath: exec.LookPath,
		runCmd: func(path string, args ...string) (string, error) {
			cmd := exec.Command(path, args...)
			hideWindow(cmd)
			out, err := cmd.CombinedOutput()
			return string(out), err
		},
	}
}

// Check verifies that yt-dlp and ffmpeg are available in .\bin\ or PATH and reads their versions.
func Check() Report {
	return checkWith(defaultEnv())
}

func checkWith(env checkEnv) Report {
	return Report{
		YTDLP:  checkBinary(env, ytdlpSpec),
		FFmpeg: checkBinary(env, ffmpegSpec),
	}
}

func checkBinary(env checkEnv, spec binarySpec) BinaryStatus {
	status := BinaryStatus{
		Name:        spec.name,
		InstallHint: fmt.Sprintf("winget install %s", spec.wingetID),
	}

	path, err := resolveBinary(env, spec.name)
	if err != nil {
		status.Err = err
		return status
	}
	status.Path = path

	out, err := env.runCmd(path, spec.versionArgs...)
	if err != nil {
		status.Err = fmt.Errorf("failed to get version from %s: %w", path, err)
		return status
	}

	status.Version = spec.parseVer(out)
	status.Available = true
	return status
}

func resolveBinary(env checkEnv, name string) (string, error) {
	fileName := name
	if env.goos == "windows" && !strings.HasSuffix(strings.ToLower(fileName), ".exe") {
		fileName += ".exe"
	}

	localPath := filepath.Join("bin", fileName)
	if info, err := env.stat(localPath); err == nil && !info.IsDir() {
		if abs, err := filepath.Abs(localPath); err == nil {
			return abs, nil
		}
		return localPath, nil
	}

	path, err := env.lookPath(name)
	if err != nil {
		return "", fmt.Errorf("not found in .\\bin\\ or PATH")
	}
	return path, nil
}

func firstLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return "unknown"
}

func parseFFmpegVersion(output string) string {
	line := firstLine(output)
	const prefix = "ffmpeg version "
	if strings.HasPrefix(line, prefix) {
		rest := strings.TrimPrefix(line, prefix)
		if fields := strings.Fields(rest); len(fields) > 0 {
			return fields[0]
		}
	}
	return line
}
