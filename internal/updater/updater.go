// Package updater implements manual GitHub Releases update checks and in-place Windows self-updates.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Version is the current application version. Overridable at build time via -ldflags.
var Version = "v0.4.0"

// DefaultRepo is the GitHub repository slug used for release checks.
const DefaultRepo = "astric-0/yt-downloader"

const defaultAPIBaseURL = "https://api.github.com"

// UpdateInfo describes the result of checking GitHub Releases for a newer version.
type UpdateInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseName     string `json:"releaseName"`
	ReleaseNotes    string `json:"releaseNotes"`
	ReleaseURL      string `json:"releaseUrl"`
	PublishedAt     string `json:"publishedAt"`
	AssetName       string `json:"assetName"`
	AssetSize       int64  `json:"assetSize"`
	DownloadURL     string `json:"downloadUrl"`
	SHA256          string `json:"sha256"`
}

// DownloadProgress reports progress during an in-app update download and swap.
type DownloadProgress struct {
	Status          string  `json:"status"`
	Percent         float64 `json:"percent"`
	DownloadedBytes int64   `json:"downloadedBytes"`
	TotalBytes      int64   `json:"totalBytes"`
}

// ApplyRequest contains the verified release asset metadata needed to apply an update.
type ApplyRequest struct {
	DownloadURL string `json:"downloadUrl"`
	SHA256      string `json:"sha256"`
	TotalBytes  int64  `json:"totalBytes"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
}

// Service checks GitHub Releases and applies in-place binary updates.
type Service struct {
	repo           string
	currentVersion string
	apiBaseURL     string
	httpClient     *http.Client
	executablePath func() (string, error)
	startProcess   func(exePath string) error
}

// New creates a Service configured for the default repository and current app version.
func New() *Service {
	return &Service{
		repo:           DefaultRepo,
		currentVersion: Version,
		apiBaseURL:     defaultAPIBaseURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
		},
		executablePath: resolvedExecutablePath,
		startProcess: func(exePath string) error {
			cmd := exec.Command(exePath)
			cmd.Dir = filepath.Dir(exePath)
			return cmd.Start()
		},
	}
}

// CurrentVersion returns the normalized current application version string.
func (s *Service) CurrentVersion() string {
	return s.currentVersion
}

// CheckForUpdate queries GitHub Releases for the latest published release and compares versions.
func (s *Service) CheckForUpdate(ctx context.Context) (UpdateInfo, error) {
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(s.apiBaseURL, "/"), s.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("create update check request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "yt-downloader/"+s.currentVersion)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("check GitHub releases: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return UpdateInfo{
			CurrentVersion:  s.currentVersion,
			UpdateAvailable: false,
		}, nil
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return UpdateInfo{}, errors.New("GitHub API rate limit reached; please try again later")
	}
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("GitHub update check failed (HTTP %d)", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return UpdateInfo{}, fmt.Errorf("parse release metadata: %w", err)
	}
	if rel.TagName == "" {
		return UpdateInfo{}, errors.New("latest GitHub release is missing a version tag")
	}

	asset, ok := selectWindowsAsset(rel.Assets)
	if !ok {
		return UpdateInfo{}, fmt.Errorf("release %s does not include a Windows .exe asset", rel.TagName)
	}

	return UpdateInfo{
		CurrentVersion:  s.currentVersion,
		LatestVersion:   rel.TagName,
		UpdateAvailable: isNewerVersion(s.currentVersion, rel.TagName),
		ReleaseName:     rel.Name,
		ReleaseNotes:    rel.Body,
		ReleaseURL:      rel.HTMLURL,
		PublishedAt:     rel.PublishedAt,
		AssetName:       asset.Name,
		AssetSize:       asset.Size,
		DownloadURL:     asset.BrowserDownloadURL,
		SHA256:          parseSHA256Digest(asset.Digest),
	}, nil
}

// ApplyUpdate downloads the release binary next to the current executable, verifies its
// optional SHA-256 digest, swaps the binaries in place, and spawns the new version.
func (s *Service) ApplyUpdate(ctx context.Context, req ApplyRequest, onProgress func(DownloadProgress)) error {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.DownloadURL)), "https://") {
		return errors.New("invalid update download URL: must use HTTPS")
	}

	exePath, err := s.executablePath()
	if err != nil {
		return fmt.Errorf("locate current executable: %w", err)
	}

	newPath := exePath + ".new"
	oldPath := exePath + ".old"

	emit := func(p DownloadProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	emit(DownloadProgress{Status: "Downloading update...", Percent: 0, TotalBytes: req.TotalBytes})

	actualSHA, downloadedBytes, err := s.downloadToFile(ctx, req.DownloadURL, newPath, req.TotalBytes, emit)
	if err != nil {
		_ = os.Remove(newPath)
		return err
	}

	totalBytes := req.TotalBytes
	if totalBytes <= 0 {
		totalBytes = downloadedBytes
	}

	if expected := strings.ToLower(strings.TrimSpace(req.SHA256)); expected != "" {
		emit(DownloadProgress{Status: "Verifying checksum...", Percent: 100, DownloadedBytes: downloadedBytes, TotalBytes: totalBytes})
		if actualSHA != expected {
			_ = os.Remove(newPath)
			return fmt.Errorf("checksum mismatch: expected %s, got %s", expected, actualSHA)
		}
	}

	emit(DownloadProgress{Status: "Replacing application binary...", Percent: 100, DownloadedBytes: downloadedBytes, TotalBytes: totalBytes})

	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.Remove(newPath)
		return fmt.Errorf("remove previous backup binary: %w", err)
	}

	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(newPath)
		if errors.Is(err, os.ErrPermission) {
			return errors.New("permission denied replacing the app in this folder; please download the update manually from GitHub")
		}
		return fmt.Errorf("move current executable aside: %w", err)
	}

	if err := os.Rename(newPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(newPath)
		return fmt.Errorf("install new executable: %w", err)
	}

	emit(DownloadProgress{Status: "Restarting...", Percent: 100, DownloadedBytes: downloadedBytes, TotalBytes: totalBytes})

	if err := s.startProcess(exePath); err != nil {
		// Roll back so the user is never left without an executable.
		_ = os.Rename(exePath, newPath)
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(newPath)
		return fmt.Errorf("launch updated executable: %w", err)
	}

	return nil
}

// CleanupOldBinary removes leftover .old / .new update artifacts beside the running executable.
// It retries briefly in case the previous process is still releasing its file lock on Windows.
func CleanupOldBinary() {
	exePath, err := resolvedExecutablePath()
	if err != nil {
		return
	}
	cleanupArtifacts(exePath, 10, 200*time.Millisecond)
}

func cleanupArtifacts(exePath string, attempts int, delay time.Duration) {
	_ = os.Remove(exePath + ".new")
	oldPath := exePath + ".old"
	for i := 0; i < attempts; i++ {
		err := os.Remove(oldPath)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(delay)
	}
}

func (s *Service) downloadToFile(
	ctx context.Context,
	downloadURL string,
	destPath string,
	expectedTotal int64,
	emit func(DownloadProgress),
) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", 0, fmt.Errorf("create download request: %w", err)
	}
	req.Header.Set("User-Agent", "yt-downloader/"+s.currentVersion)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("download update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("download update failed (HTTP %d)", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = expectedTotal
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", 0, errors.New("permission denied writing update to the application folder; please download manually from GitHub")
		}
		return "", 0, fmt.Errorf("create staging binary: %w", err)
	}

	hasher := sha256.New()
	writer := io.MultiWriter(out, hasher)
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Time{}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := writer.Write(buf[:n]); writeErr != nil {
				_ = out.Close()
				return "", 0, fmt.Errorf("write staging binary: %w", writeErr)
			}
			downloaded += int64(n)
			now := time.Now()
			if lastEmit.IsZero() || now.Sub(lastEmit) >= 100*time.Millisecond {
				emit(DownloadProgress{
					Status:          "Downloading update...",
					Percent:         computePercent(downloaded, total),
					DownloadedBytes: downloaded,
					TotalBytes:      total,
				})
				lastEmit = now
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			return "", 0, fmt.Errorf("read update stream: %w", readErr)
		}
	}

	if err := out.Close(); err != nil {
		return "", 0, fmt.Errorf("flush staging binary: %w", err)
	}

	emit(DownloadProgress{
		Status:          "Downloading update...",
		Percent:         100,
		DownloadedBytes: downloaded,
		TotalBytes:      total,
	})

	return hex.EncodeToString(hasher.Sum(nil)), downloaded, nil
}

func computePercent(downloaded, total int64) float64 {
	if total <= 0 {
		return 0
	}
	pct := float64(downloaded) * 100 / float64(total)
	if pct > 100 {
		return 100
	}
	return pct
}

func resolvedExecutablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return p, nil
	}
	return resolved, nil
}

func selectWindowsAsset(assets []githubAsset) (githubAsset, bool) {
	var fallback *githubAsset
	for i := range assets {
		name := strings.ToLower(assets[i].Name)
		if !strings.HasSuffix(name, ".exe") {
			continue
		}
		if strings.Contains(name, "windows") && strings.Contains(name, "amd64") {
			return assets[i], true
		}
		if fallback == nil {
			fallback = &assets[i]
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return githubAsset{}, false
}

func parseSHA256Digest(digest string) string {
	trimmed := strings.TrimSpace(digest)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "sha256:") {
		return strings.ToLower(strings.TrimSpace(trimmed[len("sha256:"):]))
	}
	return ""
}

type semver struct {
	major      int
	minor      int
	patch      int
	prerelease string
}

func parseSemver(raw string) (semver, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if s == "" {
		return semver{}, false
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semver{}, false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 0 {
		return semver{}, false
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil || minor < 0 {
		return semver{}, false
	}
	patch := 0
	if len(parts) == 3 {
		patch, err = strconv.Atoi(parts[2])
		if err != nil || patch < 0 {
			return semver{}, false
		}
	}
	return semver{major: major, minor: minor, patch: patch, prerelease: pre}, true
}

func isNewerVersion(currentRaw, latestRaw string) bool {
	latest, ok := parseSemver(latestRaw)
	if !ok {
		return false
	}
	current, ok := parseSemver(currentRaw)
	if !ok {
		return true
	}
	if latest.major != current.major {
		return latest.major > current.major
	}
	if latest.minor != current.minor {
		return latest.minor > current.minor
	}
	if latest.patch != current.patch {
		return latest.patch > current.patch
	}
	// Stable release is newer than a prerelease of the same core version.
	if current.prerelease != "" && latest.prerelease == "" {
		return true
	}
	if current.prerelease != "" && latest.prerelease != "" {
		return latest.prerelease > current.prerelease
	}
	return false
}
