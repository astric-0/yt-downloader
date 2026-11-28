package main

import (
	"embed"
	"io/fs"
	"log"

	"github.com/astric-0/yt-downloader/internal/app"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend
var assets embed.FS

func main() {
	frontendFS, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}

	application := app.New()

	err = wails.Run(&options.App{
		Title:     "YT Downloader",
		Width:     1040,
		Height:    760,
		MinWidth:  860,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: frontendFS,
		},
		BackgroundColour: &options.RGBA{R: 15, G: 23, B: 42, A: 1},
		OnStartup:        application.Startup,
		Bind: []any{
			application,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
