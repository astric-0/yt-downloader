package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/astric-0/yt-downloader/internal/deps"
	"github.com/astric-0/yt-downloader/internal/downloader"
	"github.com/astric-0/yt-downloader/internal/updater"
)

type stubDownloader struct {
	metadata       *downloader.VideoInfo
	metadataErr    error
	lastFullOpts   downloader.DownloadOptions
	fullErr        error
	lastClipOpts   downloader.ClipDownloadOptions
	clipResults    []downloader.ClipResult
	clipErr        error
	lastThumbOpts  downloader.ThumbnailOptions
	thumbResult    downloader.ThumbnailResult
	thumbErr       error
}

func (s *stubDownloader) FetchMetadata(_ context.Context, _ string) (*downloader.VideoInfo, error) {
	return s.metadata, s.metadataErr
}

func (s *stubDownloader) ResolveOutputPath(_ context.Context, _ downloader.DownloadOptions) (string, error) {
	return "", errors.New("not stubbed")
}

func (s *stubDownloader) Download(_ context.Context, opts downloader.DownloadOptions) error {
	s.lastFullOpts = opts
	if opts.OnProgress != nil {
		opts.OnProgress(downloader.Progress{Status: "downloading", Percent: 50})
	}
	return s.fullErr
}

func (s *stubDownloader) DownloadClips(_ context.Context, opts downloader.ClipDownloadOptions) ([]downloader.ClipResult, error) {
	s.lastClipOpts = opts
	if opts.OnProgress != nil {
		opts.OnProgress(0, downloader.Progress{Status: "downloading", Percent: 75})
	}
	return s.clipResults, s.clipErr
}

func (s *stubDownloader) DownloadThumbnail(_ context.Context, opts downloader.ThumbnailOptions) (downloader.ThumbnailResult, error) {
	s.lastThumbOpts = opts
	return s.thumbResult, s.thumbErr
}

func TestCheckDependencies(t *testing.T) {
	a := New()
	a.checkDeps = func() deps.Report {
		return deps.Report{
			YTDLP:  deps.BinaryStatus{Name: "yt-dlp", Available: true, Version: "2026.01.01", Path: "yt-dlp.exe"},
			FFmpeg: deps.BinaryStatus{Name: "ffmpeg", Available: false, InstallHint: "winget install Gyan.FFmpeg", Err: errors.New("not found")},
		}
	}
	var calledWith deps.Report
	a.newDownloader = func(r deps.Report) mediaDownloader {
		calledWith = r
		return &stubDownloader{}
	}

	status := a.CheckDependencies()
	if status.AllAvailable {
		t.Fatal("expected AllAvailable=false when ffmpeg is missing")
	}
	if !status.YTDLP.Available || status.YTDLP.Version != "2026.01.01" {
		t.Fatalf("unexpected ytdlp status: %+v", status.YTDLP)
	}
	if status.FFmpeg.Error != "not found" || status.FFmpeg.InstallHint != "winget install Gyan.FFmpeg" {
		t.Fatalf("unexpected ffmpeg status: %+v", status.FFmpeg)
	}
	if calledWith.YTDLP.Path != "yt-dlp.exe" {
		t.Fatalf("expected newDownloader to receive report, got %+v", calledWith)
	}
}

func TestSelectDownloadDir(t *testing.T) {
	a := New()
	a.userHomeDir = func() (string, error) { return "", errors.New("no home") }

	if got := a.DefaultDownloadDir(); got != "." {
		t.Fatalf("expected fallback '.', got %q", got)
	}

	a.openDirDialog = func(_, defaultDir string) (string, error) {
		if defaultDir != "C:\\Videos" {
			t.Fatalf("expected defaultDir C:\\Videos, got %q", defaultDir)
		}
		return "", nil
	}
	got, err := a.SelectDownloadDir("C:\\Videos")
	if err != nil || got != "C:\\Videos" {
		t.Fatalf("expected cancelled dialog to keep currentDir, got (%q, %v)", got, err)
	}

	a.openDirDialog = func(_, _ string) (string, error) {
		return "D:\\Edits", nil
	}
	got, err = a.SelectDownloadDir("C:\\Videos")
	if err != nil || got != "D:\\Edits" {
		t.Fatalf("expected D:\\Edits, got (%q, %v)", got, err)
	}
}

func TestValidateClip(t *testing.T) {
	a := New()

	res := a.ValidateClip("00:10", "00:30", 120)
	if !res.Valid || res.StartSec != 10 || res.EndSec != 30 || res.Error != "" {
		t.Fatalf("expected valid clip, got %+v", res)
	}

	bad := a.ValidateClip("01:00", "00:30", 120)
	if bad.Valid || bad.Error == "" {
		t.Fatalf("expected invalid clip when end <= start, got %+v", bad)
	}
}

func TestDownloadFullVideoAndEvents(t *testing.T) {
	stub := &stubDownloader{}
	var emittedName string
	var emittedData []any

	a := New()
	a.dl = stub
	a.emitEvent = func(name string, data ...any) {
		emittedName = name
		emittedData = data
	}

	err := a.DownloadFullVideo(FullVideoRequest{
		URL:         "https://youtube.com/watch?v=abc",
		OutputDir:   "C:\\Out",
		Name:        "My Clip",
		MaxHeight:   1080,
		MergeFormat: "mp4",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stub.lastFullOpts.Name != "My Clip" || stub.lastFullOpts.MaxHeight != 1080 {
		t.Fatalf("options not forwarded: %+v", stub.lastFullOpts)
	}
	if emittedName != "download:progress" || len(emittedData) != 1 {
		t.Fatalf("expected download:progress event, got %q (%d args)", emittedName, len(emittedData))
	}
}

func TestDownloadClipsAndEvents(t *testing.T) {
	stub := &stubDownloader{
		clipResults: []downloader.ClipResult{
			{Index: 0, Clip: downloader.ClipSpec{Start: "00:10", End: "00:20"}, OutputPath: "C:\\Out\\c1.wav"},
			{Index: 1, Clip: downloader.ClipSpec{Start: "02:00", End: "01:00"}, Err: errors.New("bad range")},
		},
	}
	var emitted ClipProgressEvent

	a := New()
	a.dl = stub
	a.emitEvent = func(name string, data ...any) {
		if name == "clip:progress" && len(data) == 1 {
			emitted = data[0].(ClipProgressEvent)
		}
	}

	results, err := a.DownloadClips(MultiClipRequest{
		URL:            "https://youtube.com/watch?v=abc",
		OutputDir:      "C:\\Out",
		PaddingSeconds: 2,
		ForceKeyframes: true,
		AudioOnly:      true,
		AudioFormat:    "wav",
		Clips: []ClipSpecInput{
			{Start: "00:10", End: "00:20", Name: "intro"},
			{Start: "02:00", End: "01:00"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !stub.lastClipOpts.AudioOnly || stub.lastClipOpts.AudioFormat != "wav" || !stub.lastClipOpts.ForceKeyframes || stub.lastClipOpts.PaddingSeconds != 2 {
		t.Fatalf("clip options not forwarded: %+v", stub.lastClipOpts)
	}
	if emitted.ClipIndex != 0 || emitted.Progress.Percent != 75 {
		t.Fatalf("unexpected clip progress event: %+v", emitted)
	}
	if len(results) != 2 || !results[0].Success || results[1].Success || results[1].Error != "bad range" {
		t.Fatalf("unexpected DTO results: %+v", results)
	}
}

type fakeFileInfo struct{}

func (fakeFileInfo) Name() string       { return "file" }
func (fakeFileInfo) Size() int64        { return 100 }
func (fakeFileInfo) Mode() os.FileMode  { return 0644 }
func (fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (fakeFileInfo) IsDir() bool        { return false }
func (fakeFileInfo) Sys() any           { return nil }

func TestCheckFullVideoConflict(t *testing.T) {
	a := New()
	existing := filepath.Join("C:\\Out", "My Video [abc].mp4")
	a.statFile = func(p string) (os.FileInfo, error) {
		if p == existing {
			return fakeFileInfo{}, nil
		}
		return nil, os.ErrNotExist
	}

	conflict, err := a.CheckFullVideoConflict(FullVideoRequest{
		OutputDir:   "C:\\Out",
		VideoTitle:  "My Video",
		VideoID:     "abc",
		MergeFormat: "mp4",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !conflict.Exists || conflict.Path != existing || conflict.Filename != "My Video [abc].mp4" {
		t.Fatalf("expected existing file conflict, got %+v", conflict)
	}

	noConflict, err := a.CheckFullVideoConflict(FullVideoRequest{
		OutputDir:   "C:\\Out",
		Name:        "Different Name",
		MergeFormat: "mp4",
	})
	if err != nil || noConflict.Exists {
		t.Fatalf("expected no conflict, got (%+v, %v)", noConflict, err)
	}
}

func TestCheckClipConflictsAndSkip(t *testing.T) {
	a := New()
	existingClip := filepath.Join("C:\\Out", "Demo [00-00-10 to 00-00-20].wav")
	a.statFile = func(p string) (os.FileInfo, error) {
		if p == existingClip {
			return fakeFileInfo{}, nil
		}
		return nil, os.ErrNotExist
	}

	conflicts, err := a.CheckClipConflicts(MultiClipRequest{
		OutputDir:   "C:\\Out",
		Title:       "Demo",
		AudioOnly:   true,
		AudioFormat: "wav",
		Clips: []ClipSpecInput{
			{Start: "00:10", End: "00:20"},
			{Start: "00:30", End: "00:40", Name: "fresh"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0].Index != 0 || conflicts[0].Path != existingClip {
		t.Fatalf("expected 1 conflict at index 0, got %+v", conflicts)
	}

	stub := &stubDownloader{
		clipResults: []downloader.ClipResult{
			{Index: 0, Clip: downloader.ClipSpec{Start: "00:10", End: "00:20", Skip: true}},
			{Index: 1, Clip: downloader.ClipSpec{Start: "00:30", End: "00:40", Name: "fresh"}, OutputPath: "C:\\Out\\fresh.wav"},
		},
	}
	a.dl = stub
	dtos, err := a.DownloadClips(MultiClipRequest{
		URL: "https://youtu.be/abc",
		Clips: []ClipSpecInput{
			{Start: "00:10", End: "00:20", Skip: true},
			{Start: "00:30", End: "00:40", Name: "fresh"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dtos[0].Skipped || dtos[0].Success || dtos[1].Skipped || !dtos[1].Success {
		t.Fatalf("unexpected skipped/success DTO states: %+v", dtos)
	}
}

func TestSessionArtifactsListAndDelete(t *testing.T) {
	dir := t.TempDir()
	otherDir := t.TempDir()

	partFile := filepath.Join(dir, "video.mp4.part")
	stemFile := filepath.Join(dir, "My Clip.f137.mp4")
	unrelatedFile := filepath.Join(dir, "existing-movie.mp4")
	outsideFile := filepath.Join(otherDir, "outside.part")

	for _, f := range []string{partFile, stemFile, unrelatedFile, outsideFile} {
		if err := os.WriteFile(f, []byte("data"), 0644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	a := New()
	a.recordSession(dir, []string{"My Clip"})

	artifacts := a.ListSessionArtifacts()
	if len(artifacts) != 2 {
		t.Fatalf("expected 2 artifacts (.part + matching stem), got %v", artifacts)
	}

	if err := a.DeleteSessionArtifacts(append(artifacts, outsideFile)); err != nil {
		t.Fatalf("DeleteSessionArtifacts error: %v", err)
	}

	if _, err := os.Stat(partFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", partFile)
	}
	if _, err := os.Stat(stemFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", stemFile)
	}
	if _, err := os.Stat(unrelatedFile); err != nil {
		t.Fatalf("expected unrelated file %s to remain, got %v", unrelatedFile, err)
	}
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("expected outside file %s to remain, got %v", outsideFile, err)
	}

	a.clipStems = map[int][]string{
		0: {"clip-zero"},
		1: {"clip-one"},
	}
	c0 := filepath.Join(dir, "clip-zero.mp4")
	c1 := filepath.Join(dir, "clip-one.mp4")
	_ = os.WriteFile(c0, []byte("0"), 0644)
	_ = os.WriteFile(c1, []byte("1"), 0644)
	gotC0 := a.ListClipArtifacts(0)
	if len(gotC0) != 1 || gotC0[0] != c0 {
		t.Fatalf("expected only clip 0 artifact %q, got %v", c0, gotC0)
	}

	// Exact clipPaths tracking works even when clipStems is empty (e.g. Fetch Info not clicked)
	// and never matches sibling clips from the same video.
	a.clipStems = nil
	auto0 := filepath.Join(dir, "Video [00-00-10 to 00-00-20].mp4")
	auto1 := filepath.Join(dir, "Video [00-00-30 to 00-00-40].mp4")
	_ = os.WriteFile(auto0, []byte("a0"), 0644)
	_ = os.WriteFile(auto1, []byte("a1"), 0644)
	a.clipPaths = map[int]string{0: auto0, 1: auto1}

	gotExact0 := a.ListClipArtifacts(0)
	if len(gotExact0) != 1 || gotExact0[0] != auto0 {
		t.Fatalf("expected only clip 0 exact path %q, got %v", auto0, gotExact0)
	}
}

type stubUpdater struct {
	version    string
	checkInfo  updater.UpdateInfo
	checkErr   error
	applyErr   error
	lastReq    updater.ApplyRequest
	emitSample bool
}

func (s *stubUpdater) CurrentVersion() string {
	return s.version
}

func (s *stubUpdater) CheckForUpdate(_ context.Context) (updater.UpdateInfo, error) {
	return s.checkInfo, s.checkErr
}

func (s *stubUpdater) ApplyUpdate(_ context.Context, req updater.ApplyRequest, onProgress func(updater.DownloadProgress)) error {
	s.lastReq = req
	if s.emitSample && onProgress != nil {
		onProgress(updater.DownloadProgress{Status: "Downloading update...", Percent: 50, DownloadedBytes: 50, TotalBytes: 100})
	}
	return s.applyErr
}

func TestUpdaterBindings(t *testing.T) {
	a := New()
	stub := &stubUpdater{
		version: "v0.2.0",
		checkInfo: updater.UpdateInfo{
			CurrentVersion:  "v0.2.0",
			LatestVersion:   "v0.3.0",
			UpdateAvailable: true,
			DownloadURL:     "https://github.com/astric-0/yt-downloader/releases/download/v0.3.0/ytd-v0.3.0-windows-amd64.exe",
		},
		emitSample: true,
	}
	a.upd = stub

	if got := a.GetAppVersion(); got != "v0.2.0" {
		t.Fatalf("expected version v0.2.0, got %q", got)
	}

	info, err := a.CheckForUpdates()
	if err != nil || !info.UpdateAvailable || info.LatestVersion != "v0.3.0" {
		t.Fatalf("unexpected CheckForUpdates result: (%+v, %v)", info, err)
	}

	var events []string
	a.emitEvent = func(name string, _ ...any) {
		events = append(events, name)
	}
	quitCalled := false
	a.quitApp = func() { quitCalled = true }

	// Cannot update while a download is active.
	a.cancelWork = func() {}
	if err := a.ApplyUpdate(updater.ApplyRequest{DownloadURL: info.DownloadURL}); err == nil {
		t.Fatal("expected ApplyUpdate to fail while download is active")
	}
	a.cancelWork = nil

	if err := a.ApplyUpdate(updater.ApplyRequest{DownloadURL: info.DownloadURL, TotalBytes: 100}); err != nil {
		t.Fatalf("ApplyUpdate error: %v", err)
	}
	if !quitCalled {
		t.Fatal("expected quitApp to be called after successful update")
	}
	if len(events) != 1 || events[0] != "update:progress" {
		t.Fatalf("expected update:progress event, got %v", events)
	}

	var opened string
	a.openBrowserURL = func(u string) { opened = u }
	if err := a.OpenExternalURL("http://example.com"); err == nil {
		t.Fatal("expected non-HTTPS URL to be rejected")
	}
	if err := a.OpenExternalURL("https://github.com/astric-0/yt-downloader/releases"); err != nil || opened == "" {
		t.Fatalf("expected HTTPS URL to open, got (%q, %v)", opened, err)
	}
}

func TestDownloadThumbnailBinding(t *testing.T) {
	stub := &stubDownloader{
		thumbResult: downloader.ThumbnailResult{
			OutputPath: `C:\Out\Video [abc].jpg`,
			Filename:   "Video [abc].jpg",
		},
	}
	a := New()
	a.dl = stub

	res, err := a.DownloadThumbnail(ThumbnailRequest{
		URL:       "https://youtu.be/abc",
		OutputDir: `C:\Out`,
		Format:    "jpg",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stub.lastThumbOpts.URL != "https://youtu.be/abc" || stub.lastThumbOpts.OutputDir != `C:\Out` || stub.lastThumbOpts.Format != "jpg" {
		t.Fatalf("thumbnail options not forwarded: %+v", stub.lastThumbOpts)
	}
	if res.OutputPath != `C:\Out\Video [abc].jpg` || res.Filename != "Video [abc].jpg" {
		t.Fatalf("unexpected thumbnail result: %+v", res)
	}
}
