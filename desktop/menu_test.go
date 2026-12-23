package main

import "testing"

func TestMenuBarQuitPolicy(t *testing.T) {
	backgrounded := 0
	hide := func() { backgrounded++ }
	for i := 1; i <= 2; i++ {
		if allowMacQuit(false, false, hide) || backgrounded != i {
			t.Fatal("ordinary quit must keep the agent alive")
		}
	}
	if !allowMacQuit(true, false, hide) || !allowMacQuit(false, true, hide) || backgrounded != 2 {
		t.Fatal("must allow full exit, updates, and system shutdown")
	}
}
