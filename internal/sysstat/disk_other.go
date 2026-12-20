//go:build !linux && !windows && !darwin

package sysstat

func disk(string) (uint64, uint64) { return 0, 0 }

func device(string) (uint64, bool) { return 0, false }
