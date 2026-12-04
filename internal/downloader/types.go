package downloader

import "context"

// Default download settings used when DownloadOptions fields are left empty.
const (
	DefaultOutputTemplate = "%(title)s [%(id)s].%(ext)s"
	DefaultMergeFormat    = "mp4"
	DefaultAudioFormat    = "wav"
	progressPrefix        = "YTD_PROGRESS|"
)

// VideoInfo holds metadata returned by yt-dlp --dump-json.
type VideoInfo struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Channel    string   `json:"channel"`
	Uploader   string   `json:"uploader"`
	Duration   float64  `json:"duration"`
	UploadDate string   `json:"upload_date"`
	WebpageURL string   `json:"webpage_url"`
	Formats    []Format `json:"formats"`
}

// Format describes a single media stream available for a video.
type Format struct {
	FormatID       string  `json:"format_id"`
	Ext            string  `json:"ext"`
	Resolution     string  `json:"resolution"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	FPS            float64 `json:"fps"`
	VCodec         string  `json:"vcodec"`
	ACodec         string  `json:"acodec"`
	Filesize       int64   `json:"filesize"`
	FilesizeApprox int64   `json:"filesize_approx"`
}

// DownloadOptions configures a video download. Only URL is required;
// zero-valued fields fall back to editing-friendly MP4 (H.264 + AAC) defaults.
type DownloadOptions struct {
	URL            string
	OutputDir      string
	OutputTemplate string
	Name           string
	Format         string
	MergeFormat    string
	MaxHeight      int
	AudioOnly      bool
	AudioFormat    string
	ForceOverwrite bool
	ExtraArgs      []string
	OnProgress     func(Progress)
}

// ClipSpec defines a single timestamped clip to extract from a video.
type ClipSpec struct {
	Start       string
	End         string
	Name        string
	OutputDir   string
	AudioOnly   bool
	AudioFormat string
	Skip        bool
}

// ClipDownloadOptions configures multi-clip extraction from a single video URL.
type ClipDownloadOptions struct {
	URL            string
	OutputDir      string
	Format         string
	MergeFormat    string
	MaxHeight      int
	Duration       float64
	PaddingSeconds float64
	ForceKeyframes bool
	AudioOnly      bool
	AudioFormat    string
	MaxConcurrency int
	ForceOverwrite bool
	ExtraArgs      []string
	Clips          []ClipSpec
	ClipContext    func(clipIndex int) context.Context
	OnClipStart    func(clipIndex int, outputPath string)
	OnProgress     func(clipIndex int, p Progress)
}

// ClipResult reports the outcome of downloading a single clip in a batch.
type ClipResult struct {
	Index      int
	Clip       ClipSpec
	OutputPath string
	Err        error
}

// Progress represents a single progress update emitted during a download.
type Progress struct {
	Status     string
	Percent    float64
	Downloaded string
	Total      string
	Speed      string
	ETA        string
}

// ThumbnailOptions configures downloading the best available thumbnail for a single video.
type ThumbnailOptions struct {
	URL       string
	OutputDir string
	Format    string // "", "original", "jpg", "png", "webp"
}

// ThumbnailResult reports the saved thumbnail location.
type ThumbnailResult struct {
	OutputPath string `json:"outputPath"`
	Filename   string `json:"filename"`
}
