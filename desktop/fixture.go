//go:build radartest

package main

import (
	"os"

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
		testCloseHook = func(w *application.WebviewWindow, quit func()) {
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
