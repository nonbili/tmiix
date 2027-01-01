package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

var runningApp atomic.Pointer[App]

func main() {
	if runAskpass() {
		return
	}
	app := NewApp()
	if !runningApp.CompareAndSwap(nil, app) {
		// Android runs main again when it recreates the activity in a live
		// process. Wails has already switched to the new WebView by now.
		runningApp.Load().uiRestarted()
		return
	}

	fullscreen := flag.Bool("fullscreen", false, "start the window in fullscreen mode")
	showVersion := flag.Bool("version", false, "print version and exit")
	showVersionShort := flag.Bool("v", false, "print version and exit")
	flag.Parse()

	if *showVersion || *showVersionShort {
		fmt.Println(appVersion)
		return
	}

	if _, err := initAppLogger(); err != nil {
		fmt.Fprintf(os.Stderr, "tmiix: log setup failed: %v\n", err)
	}

	startState := application.WindowStateMaximised
	if *fullscreen {
		startState = application.WindowStateFullscreen
	}

	desktop := application.New(application.Options{
		Name:        "tmiix",
		Description: "The missing tmux GUI",
		Icon:        platformAppIcon(),
		Services:    []application.Service{application.NewService(app)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown:  func() { app.shutdown(app.ctx) },
		// Go's signal handlers crash the app on iOS.
		DisableDefaultSignalHandler: runtime.GOOS == "ios",
	})
	app.startup(context.Background())
	window := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "tmiix",
		Width:            1280,
		Height:           820,
		MinWidth:         960,
		MinHeight:        640,
		Hidden:           true,
		StartState:       startState,
		BackgroundColour: application.NewRGB(0x0d, 0x11, 0x17),
		EnableFileDrop:   true,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHidden,
		},
	})
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(_ *application.WindowEvent) {
		installNavigationGuard()
		window.Show()
	})
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		desktop.Event.Emit("files:dropped", event.Context().DroppedFiles())
	})
	err := desktop.Run()
	if err != nil {
		log.Printf("wails run failed: %v", err)
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
	}
}
