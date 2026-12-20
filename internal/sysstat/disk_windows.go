package sysstat

import (
	"golang.org/x/sys/windows"
	"os"
)

func disk(path string) (uint64, uint64) {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return 0, 0
	}
	var total, free uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, nil) != nil {
		return 0, 0
	}
	return total, free
}

func device(path string) (uint64, bool) {
	f, e := os.Open(path)
	if e != nil {
		return 0, false
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) != nil {
		return 0, false
	}
	return uint64(info.VolumeSerialNumber), true
}
