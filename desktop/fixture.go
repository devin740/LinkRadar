//go:build radartest

package main

import (
	"github.com/wailsapp/wails/v3/pkg/events"
	"os"
	"runtime"

	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/zalando/go-keyring"
)

func init() {
	windowsOptions.WebviewUserDataPath = os.Getenv("LR_TEST_VIEW")
	windowsOptions.AdditionalBrowserArgs = []string{"--remote-debugging-port=" + os.Getenv("LR_TEST_PORT")}
	keyring.MockInit()
	testWindow = true
	if request := os.Getenv("LR_TEST_CLOSE"); request != "" {
		testCloseHook = func(w *application.WebviewWindow, quit, requestQuit, reopen func()) {
			if runtime.GOOS == "darwin" {
				w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
					go func() {
						w.Show()
						time.Sleep(800 * time.Millisecond)
						if !w.IsVisible() {
							quit()
							return
						}
						w.Close()
						time.Sleep(time.Second)
						if w.IsVisible() {
							quit()
							return
						}
						reopen()
						time.Sleep(800 * time.Millisecond)
						if !w.IsVisible() {
							quit()
							return
						}
						// Trigger the native terminate: path without setting the
						// full-exit flag. The same window must remain restorable.
						requestQuit()
						time.Sleep(time.Second)
						if w.IsVisible() {
							quit()
							return
						}
						reopen()
						time.Sleep(800 * time.Millisecond)
						if w.IsVisible() {
							_ = os.WriteFile(request+".verified", nil, 0600)
						}
						quit()
					}()
				})
				return
			}
			go func() {
				closed := false
				for {
					if _, err := os.Stat(request + ".exit"); err == nil {
						quit()
						return
					}
					if _, e := os.Stat(request); !closed && e == nil {
						w.Close()
						closed = true
						_ = os.WriteFile(request+".ack", nil, 0600)
					}
					time.Sleep(100 * time.Millisecond)
				}
			}()
		}
	}
}
