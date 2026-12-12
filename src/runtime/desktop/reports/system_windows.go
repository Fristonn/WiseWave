package reports

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

func addPlatformInfo(info *SystemInfo) {
	version := windows.RtlGetVersion()
	info.OSVersion = fmt.Sprintf("%d.%d.%d", version.MajorVersion, version.MinorVersion, version.BuildNumber)
	status := struct {
		length, memoryLoad                                                                                                           uint32
		totalPhysical, availablePhysical, totalPageFile, availablePageFile, totalVirtual, availableVirtual, availableExtendedVirtual uint64
	}{}
	status.length = uint32(unsafe.Sizeof(status))
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if result, _, _ := proc.Call(uintptr(unsafe.Pointer(&status))); result != 0 {
		info.MemoryMiB = status.totalPhysical / (1 << 20)
	}
}
