package main

import (
	"embed"
	"github.com/devin740/LinkRadar/desktop/internal/bridge"
	"github.com/devin740/LinkRadar/desktop/internal/update"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
)

//go:embed icon.png mac-icon.png mac-tray.png
var resources embed.FS
var testWindow bool
var testCloseHook func(*application.WebviewWindow, func(), func(), func())
var windowsOptions application.WindowsOptions
var hostArch = runtime.GOARCH

func main() {
	icon, _ := resources.ReadFile("icon.png")
	if runtime.GOOS == "darwin" {
		icon, _ = resources.ReadFile("mac-icon.png")
	}
	svc := &bridge.Service{}
	if dir, err := os.UserCacheDir(); err == nil && !testWindow {
		svc.Updates = update.New(filepath.Join(dir, "LinkRadar", "updates"))
	}
	var window *application.WebviewWindow
	var quitting, menuOnly atomic.Bool
	show := func() {
		if window != nil && !quitting.Load() {
			if menuOnly.Swap(false) {
				application.InvokeSync(func() { setMenuBarOnly(false) })
			}
			window.UnMinimise()
			window.Show()
			window.Focus()
		}
	}
	instanceKey := "net.linkradar.desktop"
	if testWindow {
		instanceKey += "." + uuid.NewString()
	}
	app := application.New(application.Options{
		Windows: windowsOptions, Name: "LinkRadar", Icon: icon, Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		Services: []application.Service{application.NewService(svc)},
		Flags:    map[string]any{"hostArch": hostArch},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(assets())},
		ShouldQuit: func() bool {
			if runtime.GOOS != "darwin" {
				return true
			}
			return allowMacQuit(quitting.Load(), systemQuitRequested(), func() {
				// Called on the AppKit thread, before Wails runs cleanup.
				menuOnly.Store(true)
				if window != nil {
					window.Hide()
				}
				setMenuBarOnly(true)
			})
		},
		OnShutdown: func() {
			quitting.Store(true)
			if svc.Updates != nil {
				svc.Updates.Stop()
			}
			svc.Disconnect()
		},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: instanceKey, OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() }},
	})
	if runtime.GOOS == "darwin" && !testWindow {
		app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
			if menuOnly.Load() {
				show()
			}
		})
	}
	svc.CopyText = app.Clipboard.SetText
	svc.OpenURL = app.Browser.OpenURL
	svc.Exit = func() {
		if !quitting.Swap(true) {
			app.Quit()
		}
	}
	svc.Startup = func() (bool, error) {
		st, e := app.Autostart.Status()
		if e != nil {
			return false, e
		}
		return st.Enabled, nil
	}
	svc.SetStartup = func(enabled bool) error {
		if enabled {
			return app.Autostart.Enable()
		}
		return app.Autostart.Disable()
	}

	svc.PickDestination = func(name string) (string, error) {
		if filepath.Ext(name) == ".txt" {
			return app.Dialog.SaveFile().SetFilename(name).AddFilter("Text", "*.txt").PromptForSingleSelection()
		}
		return app.Dialog.SaveFile().SetFilename(name).AddFilter("PostgreSQL", "*.dump").PromptForSingleSelection()
	}
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Mac:        application.MacWindow{TitleBar: application.MacTitleBarHidden},
		StartState: application.WindowStateNormal, Hidden: true, ZoomControlEnabled: true, Title: "LinkRadar", Width: 1280, Height: 800, MinWidth: 560, MinHeight: 480, URL: "/", BackgroundColour: application.NewRGB(7, 7, 8)})
	if !testWindow {
		var first sync.Once
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			first.Do(func() {
				if svc.Updates != nil {
					go svc.Updates.Run()
				}
				if screen, err := window.GetScreen(); err == nil && screen != nil && screen.WorkArea.Width > 0 && screen.WorkArea.Height > 0 {
					area := screen.WorkArea
					window.SetSize(max(560, min(1640, area.Width*89/100)), max(480, min(1020, area.Height*89/100)))
				}
				window.Center()
				if !menuOnly.Load() && !quitting.Load() {
					window.Show()
				}
			})
		})
	}
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		// On macOS keep the same webview and agent alive, even during startup or reconnect.
		if !quitting.Load() && (runtime.GOOS == "darwin" || svc.Background.Load()) {
			e.Cancel()
			window.Hide()
		}
	})
	if testCloseHook != nil {
		testCloseHook(window, svc.Quit, app.Quit, show)
	}
	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		mono, _ := resources.ReadFile("mac-tray.png")
		tray.SetTemplateIcon(mono)
	} else {
		tray.SetIcon(icon)
		tray.OnClick(show)
	}
	menu := application.NewMenu()
	menu.Add("显示 LinkRadar").OnClick(func(*application.Context) { show() })
	menu.Add("暂停本机采集").OnClick(func(*application.Context) {
		go func() {
			if e := bridge.PauseLocal(svc); e != nil {
				app.Dialog.Error().SetMessage(e.Error()).Show()
			}
		}()
	})
	menu.Add("完全退出").OnClick(func(*application.Context) { svc.Quit() })
	tray.SetMenu(menu)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// Quit in the Dock and Cmd-Q dismiss the UI. An explicit full exit (also
// used by the updater) and macOS logout/restart must still reach cleanup.
func allowMacQuit(explicit, system bool, background func()) bool {
	if explicit || system {
		return true
	}
	background()
	return false
}
