// The desktop spike verifies GTK startup and WebKit page loading.
package main

import (
	"fmt"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	app := application.New(application.Options{
		Name: "Docket desktop probe",
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Docket desktop probe",
		Width:  640,
		Height: 360,
		HTML: `<!doctype html>
<html lang="en"><meta charset="utf-8"><title>Docket desktop probe</title>
<h1>Docket desktop probe</h1><p>Embedded page loaded.</p></html>`,
	})
	window.OnWindowEvent(events.Linux.WindowLoadFinished, func(_ *application.WindowEvent) {
		fmt.Println("docket-webview-load-finished")
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
