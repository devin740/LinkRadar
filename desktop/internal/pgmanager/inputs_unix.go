//go:build !windows

package pgmanager

func initInputs(string) (string, func(), error) { return "", func() {}, nil }
