package downloader

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeThumbnailFormat(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"original", "", false},
		{"none", "", false},
		{"JPG", "jpg", false},
		{"jpeg", "jpg", false},
		{"png", "png", false},
		{"webp", "webp", false},
		{"gif", "", true},
	}

	for _, tc := range cases {
		got, err := NormalizeThumbnailFormat(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("NormalizeThumbnailFormat(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
		if got != tc.want {
			t.Fatalf("NormalizeThumbnailFormat(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildThumbnailArgs(t *testing.T) {
	d := New("yt-dlp", `C:\tools\ffmpeg.exe`)

	gotOrig, normOrig, err := d.buildThumbnailArgs(ThumbnailOptions{
		URL:       "https://youtu.be/abc123",
		OutputDir: filepath.Join("C:", "Out"),
		Format:    "original",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if normOrig != "" {
		t.Fatalf("expected empty normalized format for original, got %q", normOrig)
	}
	wantOrig := []string{
		"--write-thumbnail",
		"--skip-download",
		"--no-playlist",
		"--no-warnings",
		"--windows-filenames",
		"-o", filepath.Join("C:", "Out", DefaultOutputTemplate),
		"--ffmpeg-location", `C:\tools\ffmpeg.exe`,
		"https://youtu.be/abc123",
	}
	if !reflect.DeepEqual(gotOrig, wantOrig) {
		t.Fatalf("buildThumbnailArgs(original) =\n  %v\nwant:\n  %v", gotOrig, wantOrig)
	}

	gotJPG, normJPG, err := d.buildThumbnailArgs(ThumbnailOptions{
		URL:    "https://youtu.be/abc123",
		Format: "jpg",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if normJPG != "jpg" {
		t.Fatalf("expected normJPG 'jpg', got %q", normJPG)
	}
	assertContainsPair(t, gotJPG, "--convert-thumbnails", "jpg")
	assertContainsPair(t, gotJPG, "-o", filepath.Join(".", DefaultOutputTemplate))
}

func TestDownloadThumbnail(t *testing.T) {
	t.Run("original format", func(t *testing.T) {
		d := New("yt-dlp", "")
		d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			return []byte("[info] Writing video thumbnail 37 to: C:\\Out\\Me at the zoo [jNQXAC9IVRw].webp\n"), nil
		}

		res, err := d.DownloadThumbnail(context.Background(), ThumbnailOptions{
			URL:       "https://youtu.be/jNQXAC9IVRw",
			OutputDir: `C:\Out`,
			Format:    "original",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantPath := `C:\Out\Me at the zoo [jNQXAC9IVRw].webp`
		if res.OutputPath != wantPath || res.Filename != "Me at the zoo [jNQXAC9IVRw].webp" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("converted format", func(t *testing.T) {
		d := New("yt-dlp", `C:\bin\ffmpeg.exe`)
		d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			out := "[info] Writing video thumbnail 37 to: C:\\Out\\Demo [abc].webp\n" +
				"[ThumbnailsConvertor] Converting thumbnail \"C:\\Out\\Demo [abc].webp\" to jpg\n"
			return []byte(out), nil
		}

		res, err := d.DownloadThumbnail(context.Background(), ThumbnailOptions{
			URL:       "https://youtu.be/abc",
			OutputDir: `C:\Out`,
			Format:    "jpg",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantPath := `C:\Out\Demo [abc].jpg`
		if res.OutputPath != wantPath || res.Filename != "Demo [abc].jpg" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("already in target format", func(t *testing.T) {
		d := New("yt-dlp", `C:\bin\ffmpeg.exe`)
		d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			out := "[info] Writing video thumbnail 37 to: C:\\Out\\Demo [abc].webp\n" +
				"[ThumbnailsConvertor] Not converting thumbnail \"C:\\Out\\Demo [abc].webp\"; already is in target format webp\n"
			return []byte(out), nil
		}

		res, err := d.DownloadThumbnail(context.Background(), ThumbnailOptions{
			URL:       "https://youtu.be/abc",
			OutputDir: `C:\Out`,
			Format:    "webp",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.OutputPath != `C:\Out\Demo [abc].webp` {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("command error", func(t *testing.T) {
		d := New("yt-dlp", "")
		d.runCmd = func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			return nil, errors.New("network failure")
		}
		if _, err := d.DownloadThumbnail(context.Background(), ThumbnailOptions{URL: "https://youtu.be/abc"}); err == nil {
			t.Fatal("expected error when command fails")
		}
	})
}
