package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AppKit invokes ShouldQuit synchronously. Inspect the current Apple event
// here, before it leaves the main thread. A session-ending quit carries
// keyAEQuitReason ('why?'), unlike a regular Dock or keyboard quit.
func systemQuitRequested() bool {
	manager := objc.ID(objc.GetClass("NSAppleEventManager")).Send(objc.RegisterName("sharedAppleEventManager"))
	event := manager.Send(objc.RegisterName("currentAppleEvent"))
	const keyAEQuitReason = uint32(0x7768793f)
	return event != 0 && event.Send(objc.RegisterName("attributeDescriptorForKeyword:"), keyAEQuitReason) != 0
}

// Main-thread only. The existing NSStatusItem, WebView and agent remain alive.
func setMenuBarOnly(only bool) {
	policy := application.ActivationPolicyRegular
	if only {
		policy = application.ActivationPolicyAccessory
	}
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	objc.Send[bool](app, objc.RegisterName("setActivationPolicy:"), int(policy))
}
