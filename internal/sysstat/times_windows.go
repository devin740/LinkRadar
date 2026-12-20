package sysstat

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	getSystemTimes     = kernel32.NewProc("GetSystemTimes")
	globalMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
)

// All values after the two DWORDs in MEMORYSTATUSEX are DWORDLONGs.
type memoryStatus struct {
	Length, Load                                                                         uint32
	Total, Available, TotalPage, AvailablePage, TotalVirtual, AvailableVirtual, Extended uint64
}

func hostTimes(s *Stats) (uint64, uint64, bool) {
	var mem memoryStatus
	mem.Length = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&mem))); ok != 0 {
		s.MemTotal, s.MemAvail = mem.Total, mem.Available
	}
	var idle, kernel, user uint64
	ok, _, _ := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	// GetSystemTimes includes the idle count in kernel time.
	if ok == 0 || kernel < idle {
		return 0, 0, false
	}
	return kernel - idle + user, kernel + user, true
}
