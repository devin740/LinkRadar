//go:build !darwin

package main

func systemQuitRequested() bool { return false }
func setMenuBarOnly(bool)       {}
