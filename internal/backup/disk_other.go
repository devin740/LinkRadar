//go:build !linux && !darwin

package backup

func diskFree(string) uint64 { return 0 }
