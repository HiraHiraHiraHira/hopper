package main

import (
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"hopper/internal/gpu"
)

func wakeExistingInstance(port int) {
	if port <= 0 {
		port = 7865
	}
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/api/focus", port), "application/json", nil)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

//go:embed resources/tray.png
var trayIconPNG []byte

//go:embed resources/icon.png
var appIconPNG []byte

var (
	TelemetryEvent = mygo.NewEvent[gpu.TelemetrySnapshot]("telemetry")
	QueueEvent     = mygo.NewEvent[gpu.QueueSnapshot]("queue")
	FileDropEvent  = mygo.NewEvent[FileDropPayload]("fileDrop")
)

func main() {
	startInTray := flag.Bool("tray", false, "Start minimized in the Windows system tray")
	captureOut := flag.String("capture", "", "Capture rendered page PNG to path after load and exit")
	captureTab := flag.String("tab", "inbox", "Initial tab when capturing screenshot")
	captureTheme := flag.String("theme", "", "Theme override for capture (light|dark)")
	captureInspect := flag.String("inspect", "", "Optional semicolon-separated asset paths to inspect during capture")
	captureRecipe := flag.String("recipe", "", "Optional initial Studio recipe ID during capture")
	captureAdvanced := flag.Bool("advanced", false, "Expand advanced Studio parameters during capture")
	captureLightbox := flag.String("lightbox", "", "Optional file path to open in Lightbox during capture")
	captureCompare := flag.String("compare", "", "Optional Lightbox compare mode during capture (split|side-by-side)")
	captureCompareWith := flag.String("compare-with", "", "Optional second image path for Lightbox compare during capture")
	captureInspector := flag.String("inspector", "1", "Whether Lightbox inspector is open during capture (0|1)")
	captureQueue := flag.Bool("queue", false, "Open QueueDrawer during capture")
	flag.Parse()

	svc := NewHopperService()
	port := svc.GetConfig().HTTPPort

	generating := os.Getenv("MYGO_GENERATE") != ""
	if !generating && *captureOut == "" {
		releaseMutex, acquired := acquireSingleInstanceMutex()
		if !acquired {
			if !*startInTray {
				wakeExistingInstance(port)
			}
			os.Exit(0)
		}
		defer releaseMutex()
	}

	if !generating && (*captureOut == "" || !gpu.TCPPortOpen(port)) {
		svc.startLocalHTTPServer()
	}
	mygo.Bind(svc)

	var quitting atomic.Bool

	mygo.App.WhenReady(func() {
		initialURL := "/"
		if *captureOut != "" {
			initialURL = "/?tab=" + *captureTab
			if *captureTheme != "" {
				initialURL += "&theme=" + *captureTheme
			}
			if *captureInspect != "" {
				initialURL += "&inspect=" + url.QueryEscape(*captureInspect)
			}
			if *captureRecipe != "" {
				initialURL += "&recipe=" + url.QueryEscape(*captureRecipe)
			}
			if *captureAdvanced {
				initialURL += "&advanced=1"
			}
			var captureAllow []string
			if *captureLightbox != "" {
				captureAllow = append(captureAllow, *captureLightbox)
				initialURL += "&lightbox=" + url.QueryEscape(*captureLightbox)
			}
			if *captureCompareWith != "" {
				captureAllow = append(captureAllow, *captureCompareWith)
				initialURL += "&compareWith=" + url.QueryEscape(*captureCompareWith)
			}
			if len(captureAllow) > 0 {
				svc.AllowSessionFiles(captureAllow)
			}
			if *captureCompare != "" {
				initialURL += "&compare=" + url.QueryEscape(*captureCompare)
			}
			if *captureInspector == "0" {
				initialURL += "&inspector=0"
			}
			if *captureQueue {
				initialURL += "&queue=1"
			}
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Hopper",
			Width:           1360,
			Height:          860,
			MinWidth:        1024,
			MinHeight:       680,
			Hidden:          *startInTray,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  52,
			Vibrancy:        mygo.VibrancyNone,
			BackgroundColor: "#fbfbfc",
			StateKey:        "hopper-studio-main",
			URL:             initialURL,
		})
		_ = win.SetIcon(appIconPNG)

		doQuit := func() {
			quitting.Store(true)
			win.Destroy()
			os.Exit(0)
		}
		svc.setWindows(win, doQuit)
		if *captureOut != "" {
			if *captureLightbox != "" || *captureTheme == "dark" {
				win.SetWindowButtonsTheme(mygo.ThemeDark)
			} else if *captureTheme == "light" {
				win.SetWindowButtonsTheme(mygo.ThemeLight)
			}
		}

		win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting.Load() {
				e.PreventDefault()
				win.Hide()
			}
		})

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				svc.AllowSessionFiles(e.Paths)
				_ = FileDropEvent.Emit(win, FileDropPayload{Paths: e.Paths})
			}
		})

		var flyout *mygo.Window
		if *captureOut == "" {
			trayMenu := mygo.NewMenu([]*mygo.MenuItem{
				{
					Label: "打开 Hopper",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						svc.ShowMainWindow()
					},
				},
				{
					Label: "释放显存",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						go func() {
							_, _ = svc.ReleaseVRAM("")
						}()
					},
				},
				mygo.Separator(),
				{
					Label: "退出 Hopper",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						doQuit()
					},
				},
			})

			tray, err := mygo.NewTray(mygo.TrayOptions{
				ID:      "hopper-studio-tray",
				Icon:    trayIconPNG,
				ToolTip: "Hopper · Local-first Creative Studio",
				Menu:    trayMenu,
			})
			if err == nil {
				tray.OnClick(func() {
					if flyout != nil && !flyout.IsDestroyed() && flyout.IsVisible() {
						flyout.Hide()
						return
					}
					if flyout == nil || flyout.IsDestroyed() {
						flyout = mygo.NewFlyout(mygo.FlyoutOptions{
							Tray:            tray,
							Width:           336,
							Height:          256,
							Shadow:          true,
							Vibrancy:        mygo.VibrancyNone,
							BackgroundColor: "#ffffff",
							URL:             "/?mode=flyout",
						})
						svc.setFlyout(flyout)
					} else {
						flyout.Show()
						flyout.Focus()
					}
				})
				tray.OnRightClick(func() {
					tray.PopUpMenu()
				})
			}
		}

		go func() {
			snap := svc.collectSnapshot()
			_ = TelemetryEvent.Emit(win, snap)
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				if quitting.Load() {
					return
				}
				s := svc.collectSnapshot()
				_ = TelemetryEvent.Emit(win, s)
				if flyout != nil && !flyout.IsDestroyed() && flyout.IsVisible() {
					_ = TelemetryEvent.Emit(flyout, s)
				}
			}
		}()

		if *captureOut != "" {
			go func() {
				time.Sleep(3500 * time.Millisecond)
				pngBytes, err := win.CapturePage()
				if err != nil {
					fmt.Fprintf(os.Stderr, "capture error: %v\n", err)
					quitting.Store(true)
					os.Exit(2)
				}
				if err := os.WriteFile(*captureOut, pngBytes, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "write capture error: %v\n", err)
					quitting.Store(true)
					os.Exit(3)
				}
				fmt.Printf("CAPTURED:%s (%d bytes)\n", *captureOut, len(pngBytes))
				quitting.Store(true)
				os.Exit(0)
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
