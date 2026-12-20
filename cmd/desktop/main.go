package main

import (
	"embed"
	"net/http"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"ptzdecklite/assets"
	"ptzdecklite/frontend"
	"ptzdecklite/internal/services"
)

//go:embed ui/desktop.html
var layout string

//go:embed ui/*.css ui/*.js
var static embed.FS

func desktopHandler(controller http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", frontend.Editor(layout))
	mux.Handle("GET /ui/", http.FileServerFS(static))
	mux.Handle("/", controller)
	return mux
}

func runWindow(controller http.Handler, minimized, background bool, show, quit <-chan struct{}) error {
	app := application.New(application.Options{
		Name:   "PTZ Deck Lite",
		Icon:   assets.Icon192PNG,
		Assets: application.AssetOptions{Handler: desktopHandler(controller)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	hasTray := runtime.GOOS == "windows"
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "PTZ Deck Lite", Width: 1240, Height: 840, MinWidth: 640, MinHeight: 460,
		Hidden: hasTray && minimized,
	})
	if hasTray && background {
		window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			e.Cancel()
			window.Hide()
		})
	}
	done := make(chan struct{})
	defer close(done)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			for {
				select {
				case <-show:
					window.Show()
					if window.IsMinimised() {
						window.Restore()
					}
					window.Focus()
					window.ExecJS("document.querySelector('[data-view=settings]')?.click()")
				case <-quit:
					app.Quit()
					return
				case <-done:
					return
				}
			}
		}()
	})
	return app.Run()
}

func main() {
	if err := services.RunDesktop(os.Args[1:], runWindow); err != nil {
		os.Exit(1)
	}
}
