// Package app provides the Wails desktop application bindings for YT Downloader.
package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/astric-0/yt-downloader/internal/deps"
	"github.com/astric-0/yt-downloader/internal/downloader"
	"github.com/astric-0/yt-downloader/internal/updater"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// BinaryInfo is a JSON-serializable summary of a single external dependency.
type BinaryInfo struct {
	Name        string `json:"name"`
	Available   bool   `json:"available"`
	Path        string `json:"path"`
	Version     string `json:"version"`
	InstallHint string `json:"installHint"`
	Error       string `json:"error"`
}

// DepsStatus summarizes yt-dlp and ffmpeg availability for the frontend banner.
type DepsStatus struct {
	AllAvailable bool       `json:"allAvailable"`
	YTDLP        BinaryInfo `json:"ytdlp"`
	FFmpeg       BinaryInfo `json:"ffmpeg"`
}

// ValidationResult is returned by ValidateClip for live UI timestamp validation.
type ValidationResult struct {
	Valid    bool    `json:"valid"`
	StartSec float64 `json:"startSec"`
	EndSec   float64 `json:"endSec"`
	Error    string  `json:"error"`
}

// FullVideoRequest configures a full-video download from the UI.
type FullVideoRequest struct {
	URL            string `json:"url"`
	OutputDir      string `json:"outputDir"`
	Name           string `json:"name"`
	VideoTitle     string `json:"videoTitle"`
	VideoID        string `json:"videoId"`
	MaxHeight      int    `json:"maxHeight"`
	MergeFormat    string `json:"mergeFormat"`
	AudioOnly      bool   `json:"audioOnly"`
	AudioFormat    string `json:"audioFormat"`
	ForceOverwrite bool   `json:"forceOverwrite"`
}

// ConflictInfo describes an existing file at the destination path.
type ConflictInfo struct {
	Exists   bool   `json:"exists"`
	Path     string `json:"path"`
	Filename string `json:"filename"`
}

// ClipConflictInfo describes an existing destination file for a specific clip.
type ClipConflictInfo struct {
	Index    int    `json:"index"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Exists   bool   `json:"exists"`
	Path     string `json:"path"`
	Filename string `json:"filename"`
}

// ClipSpecInput represents a single clip row in the UI clip-list builder.
type ClipSpecInput struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Name  string `json:"name"`
	Skip  bool   `json:"skip"`
}

// MultiClipRequest configures a multi-clip download batch from the UI.
type MultiClipRequest struct {
	URL            string          `json:"url"`
	OutputDir      string          `json:"outputDir"`
	Title          string          `json:"title"`
	MaxHeight      int             `json:"maxHeight"`
	MergeFormat    string          `json:"mergeFormat"`
	Duration       float64         `json:"duration"`
	PaddingSeconds float64         `json:"paddingSeconds"`
	ForceKeyframes bool            `json:"forceKeyframes"`
	AudioOnly      bool            `json:"audioOnly"`
	AudioFormat    string          `json:"audioFormat"`
	MaxConcurrency int             `json:"maxConcurrency"`
	ForceOverwrite bool            `json:"forceOverwrite"`
	Clips          []ClipSpecInput `json:"clips"`
}

// ClipProgressEvent is emitted via Wails runtime events for per-clip progress updates.
type ClipProgressEvent struct {
	ClipIndex int                 `json:"clipIndex"`
	Progress  downloader.Progress `json:"progress"`
}

// ClipResultDTO is a JSON-serializable outcome for a single clip in a batch.
type ClipResultDTO struct {
	Index      int    `json:"index"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Name       string `json:"name"`
	OutputPath string `json:"outputPath"`
	Success    bool   `json:"success"`
	Skipped    bool   `json:"skipped"`
	Stopped    bool   `json:"stopped"`
	Error      string `json:"error"`
}

type ThumbnailRequest struct {
	URL       string `json:"url"`
	OutputDir string `json:"outputDir"`
	Format    string `json:"format"`
}

type mediaDownloader interface {
	FetchMetadata(ctx context.Context, url string) (*downloader.VideoInfo, error)
	ResolveOutputPath(ctx context.Context, opts downloader.DownloadOptions) (string, error)
	Download(ctx context.Context, opts downloader.DownloadOptions) error
	DownloadClips(ctx context.Context, opts downloader.ClipDownloadOptions) ([]downloader.ClipResult, error)
	DownloadThumbnail(ctx context.Context, opts downloader.ThumbnailOptions) (downloader.ThumbnailResult, error)
}

type appUpdater interface {
	CurrentVersion() string
	CheckForUpdate(ctx context.Context) (updater.UpdateInfo, error)
	ApplyUpdate(ctx context.Context, req updater.ApplyRequest, onProgress func(updater.DownloadProgress)) error
}

// App is the Wails application struct bound to the desktop frontend.
type App struct {
	ctx            context.Context
	checkDeps      func() deps.Report
	newDownloader  func(deps.Report) mediaDownloader
	dl             mediaDownloader
	upd            appUpdater
	cleanupOld     func()
	quitApp        func()
	openBrowserURL func(url string)
	emitEvent      func(name string, data ...any)
	openDirDialog  func(title, defaultDir string) (string, error)
	userHomeDir    func() (string, error)
	statFile       func(string) (os.FileInfo, error)

	mu               sync.Mutex
	cancelWork       context.CancelFunc
	updating         bool
	clipCancels      map[int]context.CancelFunc
	clipStems        map[int][]string
	clipPaths        map[int]string
	lastSessionDir   string
	lastSessionStart time.Time
	lastSessionStems []string
}

// New creates an App wired to the real dependency checker, downloader, and Wails runtime.
func New() *App {
	a := &App{
		checkDeps: deps.Check,
		newDownloader: func(r deps.Report) mediaDownloader {
			return downloader.NewFromReport(r)
		},
		upd:         updater.New(),
		cleanupOld:  updater.CleanupOldBinary,
		userHomeDir: os.UserHomeDir,
		statFile:    os.Stat,
	}
	a.emitEvent = func(name string, data ...any) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, name, data...)
		}
	}
	a.quitApp = func() {
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	}
	a.openBrowserURL = func(rawURL string) {
		if a.ctx != nil {
			runtime.BrowserOpenURL(a.ctx, rawURL)
		}
	}
	a.openDirDialog = func(title, defaultDir string) (string, error) {
		if a.ctx == nil {
			return "", errors.New("application context not initialized")
		}
		return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
			Title:            title,
			DefaultDirectory: defaultDir,
		})
	}
	a.dl = downloader.New("", "")
	return a
}

// Startup is called by Wails when the app window is created.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	if a.cleanupOld != nil {
		go a.cleanupOld()
	}
}

// GetAppVersion returns the current YT Downloader version string.
func (a *App) GetAppVersion() string {
	return a.upd.CurrentVersion()
}

// CheckForUpdates queries GitHub Releases for a newer version of YT Downloader.
func (a *App) CheckForUpdates() (updater.UpdateInfo, error) {
	return a.upd.CheckForUpdate(a.baseContext())
}

// ApplyUpdate downloads and verifies the release binary, swaps it in place, and restarts the app.
func (a *App) ApplyUpdate(req updater.ApplyRequest) error {
	a.mu.Lock()
	if a.cancelWork != nil {
		a.mu.Unlock()
		return errors.New("please wait for active downloads to finish or stop them before updating")
	}
	if a.updating {
		a.mu.Unlock()
		return errors.New("an update is already in progress")
	}
	a.updating = true
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.updating = false
		a.mu.Unlock()
	}()

	err := a.upd.ApplyUpdate(a.baseContext(), req, func(p updater.DownloadProgress) {
		a.emitEvent("update:progress", p)
	})
	if err != nil {
		return err
	}

	if a.quitApp != nil {
		a.quitApp()
	}
	return nil
}

// OpenExternalURL opens an HTTPS URL in the user's default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return errors.New("only HTTPS URLs can be opened")
	}
	if a.openBrowserURL != nil {
		a.openBrowserURL(trimmed)
	}
	return nil
}

// CheckDependencies inspects yt-dlp and ffmpeg availability and refreshes the downloader paths.
func (a *App) CheckDependencies() DepsStatus {
	report := a.checkDeps()
	a.mu.Lock()
	a.dl = a.newDownloader(report)
	a.mu.Unlock()

	return DepsStatus{
		AllAvailable: report.AllAvailable(),
		YTDLP:        toBinaryInfo(report.YTDLP),
		FFmpeg:       toBinaryInfo(report.FFmpeg),
	}
}

func toBinaryInfo(s deps.BinaryStatus) BinaryInfo {
	var errMsg string
	if s.Err != nil {
		errMsg = s.Err.Error()
	}
	return BinaryInfo{
		Name:        s.Name,
		Available:   s.Available,
		Path:        s.Path,
		Version:     s.Version,
		InstallHint: s.InstallHint,
		Error:       errMsg,
	}
}

// DefaultDownloadDir returns the user's Downloads folder, falling back to the current directory.
func (a *App) DefaultDownloadDir() string {
	home, err := a.userHomeDir()
	if err != nil || home == "" {
		return "."
	}
	downloads := filepath.Join(home, "Downloads")
	if info, statErr := os.Stat(downloads); statErr == nil && info.IsDir() {
		return downloads
	}
	return home
}

// SelectDownloadDir opens a native OS directory picker dialog.
func (a *App) SelectDownloadDir(currentDir string) (string, error) {
	if currentDir == "" {
		currentDir = a.DefaultDownloadDir()
	}
	selected, err := a.openDirDialog("Choose Download Folder", currentDir)
	if err != nil {
		return "", err
	}
	if selected == "" {
		return currentDir, nil
	}
	return selected, nil
}

// FetchVideoInfo fetches metadata for a YouTube URL using yt-dlp --dump-json.
func (a *App) FetchVideoInfo(url string) (*downloader.VideoInfo, error) {
	ctx := a.baseContext()
	return a.currentDownloader().FetchMetadata(ctx, url)
}

// DownloadThumbnail downloads the best available thumbnail for a single video URL.
func (a *App) DownloadThumbnail(req ThumbnailRequest) (downloader.ThumbnailResult, error) {
	return a.currentDownloader().DownloadThumbnail(a.baseContext(), downloader.ThumbnailOptions{
		URL:       req.URL,
		OutputDir: req.OutputDir,
		Format:    req.Format,
	})
}

// ValidateClip validates a start/end timestamp range against an optional video duration.
func (a *App) ValidateClip(startStr, endStr string, videoDuration float64) ValidationResult {
	startSec, endSec, err := downloader.ValidateClipRange(startStr, endStr, videoDuration)
	if err != nil {
		return ValidationResult{
			Valid: false,
			Error: err.Error(),
		}
	}
	return ValidationResult{
		Valid:    true,
		StartSec: startSec,
		EndSec:   endSec,
	}
}

// CheckFullVideoConflict checks whether the full-video destination file already exists.
func (a *App) CheckFullVideoConflict(req FullVideoRequest) (ConflictInfo, error) {
	opts := downloader.DownloadOptions{
		URL:         req.URL,
		OutputDir:   req.OutputDir,
		Name:        req.Name,
		MaxHeight:   req.MaxHeight,
		MergeFormat: req.MergeFormat,
		AudioOnly:   req.AudioOnly,
		AudioFormat: req.AudioFormat,
	}

	var targetPath string
	if strings.TrimSpace(req.Name) == "" && req.URL != "" {
		if resolved, err := a.currentDownloader().ResolveOutputPath(a.baseContext(), opts); err == nil && resolved != "" {
			targetPath = resolved
		}
	}

	if targetPath == "" {
		title := req.VideoTitle
		videoID := req.VideoID
		if req.Name == "" && (title == "" || videoID == "") && req.URL != "" {
			info, err := a.FetchVideoInfo(req.URL)
			if err != nil {
				return ConflictInfo{}, err
			}
			title = info.Title
			videoID = info.ID
		}
		targetPath = downloader.ResolveFullVideoOutputPath(opts, title, videoID)
	}

	return ConflictInfo{
		Exists:   a.fileExists(targetPath),
		Path:     targetPath,
		Filename: filepath.Base(targetPath),
	}, nil
}

// CheckClipConflicts checks which clips in a batch already exist at their destination paths.
func (a *App) CheckClipConflicts(req MultiClipRequest) ([]ClipConflictInfo, error) {
	title := req.Title
	if title == "" && req.URL != "" {
		for _, c := range req.Clips {
			if c.Name == "" {
				info, err := a.FetchVideoInfo(req.URL)
				if err != nil {
					return nil, err
				}
				title = info.Title
				break
			}
		}
	}

	opts := downloader.ClipDownloadOptions{
		OutputDir:   req.OutputDir,
		MergeFormat: req.MergeFormat,
		AudioOnly:   req.AudioOnly,
		AudioFormat: req.AudioFormat,
	}

	var conflicts []ClipConflictInfo
	for i, c := range req.Clips {
		startSec, endSec, err := downloader.ValidateClipRange(c.Start, c.End, req.Duration)
		if err != nil {
			continue
		}
		clip := downloader.ClipSpec{Start: c.Start, End: c.End, Name: c.Name}
		targetPath := downloader.ResolveClipOutputPath(opts, clip, title, startSec, endSec)
		if a.fileExists(targetPath) {
			conflicts = append(conflicts, ClipConflictInfo{
				Index:    i,
				Start:    c.Start,
				End:      c.End,
				Exists:   true,
				Path:     targetPath,
				Filename: filepath.Base(targetPath),
			})
		}
	}
	return conflicts, nil
}

func (a *App) fileExists(path string) bool {
	info, err := a.statFile(path)
	return err == nil && !info.IsDir()
}

// DownloadFullVideo downloads a full video and emits "download:progress" events.
func (a *App) DownloadFullVideo(req FullVideoRequest) error {
	ctx, cancel := a.beginWork()
	defer cancel()

	opts := downloader.DownloadOptions{
		URL:            req.URL,
		OutputDir:      req.OutputDir,
		Name:           req.Name,
		MaxHeight:      req.MaxHeight,
		MergeFormat:    req.MergeFormat,
		AudioOnly:      req.AudioOnly,
		AudioFormat:    req.AudioFormat,
		ForceOverwrite: req.ForceOverwrite,
		OnProgress: func(p downloader.Progress) {
			a.emitEvent("download:progress", p)
		},
	}

	var stems []string
	if strings.TrimSpace(req.Name) != "" {
		stems = append(stems, downloader.SanitizeFilename(req.Name))
	} else if req.VideoTitle != "" {
		stems = append(stems, downloader.SanitizeFilename(req.VideoTitle))
	}
	a.recordSession(req.OutputDir, stems)

	return a.currentDownloader().Download(ctx, opts)
}

// DownloadClips extracts multiple timestamped clips and emits "clip:progress" events.
func (a *App) DownloadClips(req MultiClipRequest) ([]ClipResultDTO, error) {
	ctx, cancel := a.beginWork()
	defer cancel()

	a.mu.Lock()
	a.clipCancels = make(map[int]context.CancelFunc, len(req.Clips))
	a.clipStems = make(map[int][]string, len(req.Clips))
	a.clipPaths = make(map[int]string, len(req.Clips))
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		for _, c := range a.clipCancels {
			c()
		}
		a.clipCancels = nil
		a.mu.Unlock()
	}()

	clips := make([]downloader.ClipSpec, len(req.Clips))
	var stems []string
	titleSanitized := downloader.SanitizeFilename(req.Title)
	for i, c := range req.Clips {
		clips[i] = downloader.ClipSpec{
			Start: c.Start,
			End:   c.End,
			Name:  c.Name,
			Skip:  c.Skip,
		}
		if strings.TrimSpace(c.Name) != "" {
			s := downloader.SanitizeFilename(c.Name)
			stems = append(stems, s)
			a.clipStems[i] = []string{s}
		} else if req.Title != "" {
			a.clipStems[i] = []string{titleSanitized}
		}
	}
	if req.Title != "" {
		stems = append(stems, titleSanitized)
	}
	a.recordSession(req.OutputDir, stems)

	opts := downloader.ClipDownloadOptions{
		URL:            req.URL,
		OutputDir:      req.OutputDir,
		MergeFormat:    req.MergeFormat,
		MaxHeight:      req.MaxHeight,
		Duration:       req.Duration,
		PaddingSeconds: req.PaddingSeconds,
		ForceKeyframes: req.ForceKeyframes,
		AudioOnly:      req.AudioOnly,
		AudioFormat:    req.AudioFormat,
		MaxConcurrency: req.MaxConcurrency,
		ForceOverwrite: req.ForceOverwrite,
		Clips:          clips,
		ClipContext: func(clipIndex int) context.Context {
			cCtx, cCancel := context.WithCancel(ctx)
			a.mu.Lock()
			if a.clipCancels != nil {
				a.clipCancels[clipIndex] = cCancel
			}
			a.mu.Unlock()
			return cCtx
		},
		OnClipStart: func(clipIndex int, outputPath string) {
			a.mu.Lock()
			if a.clipPaths != nil {
				a.clipPaths[clipIndex] = outputPath
			}
			a.mu.Unlock()
		},
		OnProgress: func(clipIndex int, p downloader.Progress) {
			a.emitEvent("clip:progress", ClipProgressEvent{
				ClipIndex: clipIndex,
				Progress:  p,
			})
		},
	}

	results, err := a.currentDownloader().DownloadClips(ctx, opts)
	dtos := make([]ClipResultDTO, len(results))
	for i, r := range results {
		var errMsg string
		stopped := errors.Is(r.Err, context.Canceled)
		if r.Err != nil && !stopped {
			errMsg = r.Err.Error()
		}
		dtos[i] = ClipResultDTO{
			Index:      r.Index,
			Start:      r.Clip.Start,
			End:        r.Clip.End,
			Name:       r.Clip.Name,
			OutputPath: r.OutputPath,
			Success:    r.Err == nil && !r.Clip.Skip,
			Skipped:    r.Clip.Skip,
			Stopped:    stopped,
			Error:      errMsg,
		}
	}
	return dtos, err
}

// CancelClip cancels a single clip in an active multi-clip batch.
func (a *App) CancelClip(clipIndex int) {
	a.mu.Lock()
	var cancel context.CancelFunc
	if a.clipCancels != nil {
		cancel = a.clipCancels[clipIndex]
	}
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// CancelDownloads cancels any currently active download operation.
func (a *App) CancelDownloads() {
	a.mu.Lock()
	cancel := a.cancelWork
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ListSessionArtifacts returns files created or left behind during the last download session.
func (a *App) ListSessionArtifacts() []string {
	a.mu.Lock()
	dir := a.lastSessionDir
	started := a.lastSessionStart
	stems := append([]string(nil), a.lastSessionStems...)
	paths := make([]string, 0, len(a.clipPaths))
	for _, p := range a.clipPaths {
		if p != "" {
			paths = append(paths, p)
		}
	}
	a.mu.Unlock()

	seen := make(map[string]struct{})
	var result []string
	for _, p := range listArtifactsInDir(dir, started, stems) {
		seen[p] = struct{}{}
		result = append(result, p)
	}
	for _, p := range paths {
		for _, match := range listArtifactsForExactPath(p, started) {
			if _, ok := seen[match]; !ok {
				seen[match] = struct{}{}
				result = append(result, match)
			}
		}
	}
	return result
}

// ListClipArtifacts returns files created or left behind for a specific clip index.
func (a *App) ListClipArtifacts(clipIndex int) []string {
	a.mu.Lock()
	dir := a.lastSessionDir
	started := a.lastSessionStart
	exactPath := a.clipPaths[clipIndex]
	var stems []string
	if a.clipStems != nil {
		stems = append([]string(nil), a.clipStems[clipIndex]...)
	}
	a.mu.Unlock()

	if exactPath != "" && !strings.Contains(exactPath, "%(") {
		return listArtifactsForExactPath(exactPath, started)
	}
	return listArtifactsInDir(dir, started, stems)
}

func listArtifactsForExactPath(exactPath string, started time.Time) []string {
	dir := filepath.Dir(exactPath)
	base := filepath.Base(exactPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	cutoff := started.Add(-2 * time.Second)
	var artifacts []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			continue
		}
		name := entry.Name()
		if name == base || (stem != "" && strings.HasPrefix(strings.ToLower(name), strings.ToLower(stem)+".")) {
			artifacts = append(artifacts, filepath.Join(dir, name))
		}
	}
	return artifacts
}

func listArtifactsInDir(dir string, started time.Time, stems []string) []string {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	cutoff := started.Add(-2 * time.Second)
	var artifacts []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			continue
		}
		name := entry.Name()
		if isDownloadArtifact(name, stems) {
			artifacts = append(artifacts, filepath.Join(dir, name))
		}
	}
	return artifacts
}

// DeleteSessionArtifacts removes the specified artifact files within the last session directory.
func (a *App) DeleteSessionArtifacts(paths []string) error {
	a.mu.Lock()
	dir := a.lastSessionDir
	a.mu.Unlock()

	if dir == "" {
		return nil
	}
	cleanDir := filepath.Clean(dir)
	for _, p := range paths {
		cleanPath := filepath.Clean(p)
		if filepath.Dir(cleanPath) != cleanDir {
			continue
		}
		if err := os.Remove(cleanPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *App) recordSession(dir string, stems []string) {
	if dir == "" {
		dir = "."
	}
	a.mu.Lock()
	a.lastSessionDir = dir
	a.lastSessionStart = time.Now()
	a.lastSessionStems = stems
	a.mu.Unlock()
}

func isDownloadArtifact(filename string, stems []string) bool {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".part") ||
		strings.HasSuffix(lower, ".ytdl") ||
		strings.HasSuffix(lower, ".temp") ||
		strings.Contains(lower, ".part-frag") {
		return true
	}
	for _, s := range stems {
		if s != "" && strings.HasPrefix(lower, strings.ToLower(s)) {
			return true
		}
	}
	return false
}

func (a *App) baseContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) currentDownloader() mediaDownloader {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dl
}

func (a *App) beginWork() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(a.baseContext())
	a.mu.Lock()
	if a.cancelWork != nil {
		a.cancelWork()
	}
	a.cancelWork = cancel
	a.mu.Unlock()

	return ctx, func() {
		cancel()
		a.mu.Lock()
		a.cancelWork = nil
		a.mu.Unlock()
	}
}
