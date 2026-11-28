package downloader

// Default download settings used when DownloadOptions fields are left empty.
const (
	DefaultOutputTemplate = "%(title)s [%(id)s].%(ext)s"
	DefaultMergeFormat    = "mp4"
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
	Format         string
	MergeFormat    string
	MaxHeight      int
	ExtraArgs      []string
	OnProgress     func(Progress)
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
