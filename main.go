package main

import (
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"

	"hopper/internal/gpu"
)

const errorAlreadyExists syscall.Errno = 183

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procCloseHandle  = kernel32.NewProc("CloseHandle")
)

func acquireSingleInstanceMutex() (syscall.Handle, bool) {
	namePtr, err := syscall.UTF16PtrFromString(`Local\HopperStudioSingleInstance`)
	if err != nil {
		return 0, true
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return 0, true
	}
	if callErr == errorAlreadyExists {
		_, _, _ = procCloseHandle.Call(h)
		return 0, false
	}
	return syscall.Handle(h), true
}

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
	flag.Parse()

	svc := NewHopperService()
	port := svc.GetConfig().HTTPPort

	if *captureOut == "" {
		mutexHandle, acquired := acquireSingleInstanceMutex()
		if !acquired {
			if !*startInTray {
				wakeExistingInstance(port)
			}
			os.Exit(0)
		}
		if mutexHandle != 0 {
			defer func() {
				_, _, _ = procCloseHandle.Call(uintptr(mutexHandle))
			}()
		}
	}

	if *captureOut == "" || !gpu.TCPPortOpen(port) {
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
