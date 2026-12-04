package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    bool
	}{
		{"v0.2.0", "v0.3.0", true},
		{"0.2.0", "v0.2.1", true},
		{"v0.2.0", "v1.0.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.3.0", "v0.2.0", false},
		{"v0.3.0-beta.1", "v0.3.0", true},
		{"v0.3.0", "v0.3.0-beta.1", false},
		{"dev", "v0.2.0", true},
		{"v0.2.0", "invalid", false},
	}

	for _, tc := range cases {
		if got := isNewerVersion(tc.current, tc.latest); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestSelectWindowsAsset(t *testing.T) {
	assets := []githubAsset{
		{Name: "ytd-v0.3.0-linux-amd64.tar.gz", BrowserDownloadURL: "https://example.com/linux"},
		{Name: "ytd-setup.exe", BrowserDownloadURL: "https://example.com/setup.exe"},
		{Name: "ytd-v0.3.0-windows-amd64.exe", BrowserDownloadURL: "https://example.com/win.exe", Digest: "sha256:abcd"},
	}
	got, ok := selectWindowsAsset(assets)
	if !ok || got.Name != "ytd-v0.3.0-windows-amd64.exe" {
		t.Fatalf("expected windows-amd64 exe, got (%+v, %v)", got, ok)
	}

	fallback, ok := selectWindowsAsset([]githubAsset{
		{Name: "checksums.txt"},
		{Name: "ytd.exe", BrowserDownloadURL: "https://example.com/ytd.exe"},
	})
	if !ok || fallback.Name != "ytd.exe" {
		t.Fatalf("expected fallback .exe, got (%+v, %v)", fallback, ok)
	}

	if _, ok := selectWindowsAsset([]githubAsset{{Name: "ytd.tar.gz"}}); ok {
		t.Fatal("expected no match when no .exe asset exists")
	}
}

func TestCheckForUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/astric-0/yt-downloader/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName:     "v0.3.0",
				Name:        "v0.3.0",
				Body:        "Added self-update support",
				HTMLURL:     "https://github.com/astric-0/yt-downloader/releases/tag/v0.3.0",
				PublishedAt: "2026-12-04T12:00:00Z",
				Assets: []githubAsset{
					{
						Name:               "ytd-v0.3.0-windows-amd64.exe",
						BrowserDownloadURL: "https://github.com/astric-0/yt-downloader/releases/download/v0.3.0/ytd-v0.3.0-windows-amd64.exe",
						Size:               12345,
						Digest:             "sha256:DeadBeef",
					},
				},
			})
		case "/repos/empty/repo/releases/latest":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/limited/repo/releases/latest":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	svc := New()
	svc.apiBaseURL = srv.URL
	svc.httpClient = srv.Client()
	svc.currentVersion = "v0.2.0"

	info, err := svc.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdate error: %v", err)
	}
	if !info.UpdateAvailable || info.LatestVersion != "v0.3.0" || info.SHA256 != "deadbeef" {
		t.Fatalf("unexpected update info: %+v", info)
	}

	svc.currentVersion = "v0.3.0"
	upToDate, err := svc.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdate up-to-date error: %v", err)
	}
	if upToDate.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable=false when already on v0.3.0, got %+v", upToDate)
	}

	svc.repo = "empty/repo"
	noReleases, err := svc.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("expected 404 to return no-update cleanly, got error: %v", err)
	}
	if noReleases.UpdateAvailable || noReleases.CurrentVersion != "v0.3.0" {
		t.Fatalf("unexpected 404 UpdateInfo: %+v", noReleases)
	}

	svc.repo = "limited/repo"
	if _, err := svc.CheckForUpdate(context.Background()); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}

func TestApplyUpdateSuccessChecksumAndRollback(t *testing.T) {
	newBytes := []byte("new-binary-payload-v0.3.0")
	sum := sha256.Sum256(newBytes)
	validSHA := hex.EncodeToString(sum[:])

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(newBytes)
	}))
	defer srv.Close()

	dir := t.TempDir()
	exePath := filepath.Join(dir, "ytd.exe")
	oldBytes := []byte("old-binary-payload-v0.2.0")
	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}

	svc := New()
	svc.httpClient = srv.Client()
	svc.executablePath = func() (string, error) { return exePath, nil }

	// 1. Rejects non-HTTPS download URLs.
	if err := svc.ApplyUpdate(context.Background(), ApplyRequest{DownloadURL: "http://example.com/ytd.exe"}, nil); err == nil {
		t.Fatal("expected error for non-HTTPS URL")
	}

	// 2. Rejects checksum mismatch without touching original binary.
	err := svc.ApplyUpdate(context.Background(), ApplyRequest{
		DownloadURL: srv.URL + "/ytd.exe",
		SHA256:      strings.Repeat("0", 64),
		TotalBytes:  int64(len(newBytes)),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	if _, statErr := os.Stat(exePath + ".new"); !os.IsNotExist(statErr) {
		t.Fatalf("expected .new staging file to be removed on checksum failure")
	}
	gotOrig, _ := os.ReadFile(exePath)
	if string(gotOrig) != string(oldBytes) {
		t.Fatalf("expected original binary unchanged, got %q", string(gotOrig))
	}

	// 3. Rolls back if launching the replacement executable fails.
	svc.startProcess = func(_ string) error { return errors.New("launch boom") }
	err = svc.ApplyUpdate(context.Background(), ApplyRequest{
		DownloadURL: srv.URL + "/ytd.exe",
		SHA256:      validSHA,
		TotalBytes:  int64(len(newBytes)),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "launch boom") {
		t.Fatalf("expected launch error, got %v", err)
	}
	gotAfterRollback, _ := os.ReadFile(exePath)
	if string(gotAfterRollback) != string(oldBytes) {
		t.Fatalf("expected rollback to restore original binary, got %q", string(gotAfterRollback))
	}

	// 4. Succeeds cleanly, emits progress, swaps binary, and cleans up .old.
	var startedPath string
	var statuses []string
	svc.startProcess = func(p string) error {
		startedPath = p
		return nil
	}
	err = svc.ApplyUpdate(context.Background(), ApplyRequest{
		DownloadURL: srv.URL + "/ytd.exe",
		SHA256:      validSHA,
		TotalBytes:  int64(len(newBytes)),
	}, func(p DownloadProgress) {
		statuses = append(statuses, p.Status)
	})
	if err != nil {
		t.Fatalf("ApplyUpdate success path error: %v", err)
	}
	if startedPath != exePath {
		t.Fatalf("expected relaunch of %q, got %q", exePath, startedPath)
	}
	gotNew, _ := os.ReadFile(exePath)
	if string(gotNew) != string(newBytes) {
		t.Fatalf("expected updated binary %q, got %q", string(newBytes), string(gotNew))
	}
	gotBackup, _ := os.ReadFile(exePath + ".old")
	if string(gotBackup) != string(oldBytes) {
		t.Fatalf("expected backup .old binary %q, got %q", string(oldBytes), string(gotBackup))
	}
	if len(statuses) == 0 || statuses[len(statuses)-1] != "Restarting..." {
		t.Fatalf("expected Restarting... final progress status, got %v", statuses)
	}

	cleanupArtifacts(exePath, 1, time.Millisecond)
	if _, statErr := os.Stat(exePath + ".old"); !os.IsNotExist(statErr) {
		t.Fatalf("expected cleanupArtifacts to remove .old file")
	}
}
