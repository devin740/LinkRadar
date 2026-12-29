package main

import "golang.org/x/sys/unix"

// Under Rosetta the process is x86_64, but the next application should
// still be installed for the Apple Silicon hardware.
func init() {
	if translated, err := unix.SysctlUint32("sysctl.proc_translated"); err == nil && translated == 1 {
		hostArch = "arm64"
	}
}
