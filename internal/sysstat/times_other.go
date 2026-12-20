//go:build !windows && !darwin

package sysstat

func hostTimes(*Stats) (uint64, uint64, bool) { return cpuTimes() }
