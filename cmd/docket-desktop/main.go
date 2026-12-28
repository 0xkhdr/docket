package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/0xkhdr/docket/cmd/docket-desktop/internal/desktop"
	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed frontend/*
var embedded embed.FS

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "docket-desktop:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("docket-desktop", flag.ContinueOnError)
	dir := flags.String("workspace", "", "workspace directory (required)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *dir == "" || flags.NArg() != 0 {
		return errors.New("usage: docket-desktop --workspace DIR")
	}
	path, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	assets, err := fs.Sub(embedded, "frontend")
	if err != nil {
		return err
	}
	store, err := workspace.Open(context.Background(), path)
	if err != nil {
		return err
	}
	defer store.Close()

	app := application.New(application.Options{
		Name:     "Docket",
		Services: []application.Service{application.NewService(desktop.New(store, path))},
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Docket", Width: 960, Height: 740, URL: "/",
	})
	window.OnWindowEvent(events.Linux.WindowLoadFinished, func(_ *application.WindowEvent) {
		fmt.Println("docket-webview-load-finished")
	})
	return app.Run()
}
