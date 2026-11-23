//go:build windows

package sysres

import (
	"syscall"
	"unsafe"
)

var (
	psapi             = syscall.NewLazyDLL("psapi.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	getProcessMemory  = psapi.NewProc("GetProcessMemoryInfo")
	getCurrentProcess = kernel32.NewProc("GetCurrentProcess")
)

// memoryCounters mirrors PROCESS_MEMORY_COUNTERS without cgo: two DWORDs, then
// pointer-sized counters.
type memoryCounters struct {
	Cb                      uint32
	PageFaultCount          uint32
	PeakWorkingSetSize      uintptr
	WorkingSetSize          uintptr
	QuotaPeakPagedPoolUsage uintptr
	QuotaPagedPoolUsage     uintptr
	QuotaPeakNonPaged       uintptr
	QuotaNonPaged           uintptr
	PagefileUsage           uintptr
	PeakPagefileUsage       uintptr
	PrivateUsage            uintptr
}

func process() Usage {
	counters := memoryCounters{Cb: uint32(unsafe.Sizeof(memoryCounters{}))}
	proc, _, _ := getCurrentProcess.Call()
	ok, _, _ := getProcessMemory.Call(proc, uintptr(unsafe.Pointer(&counters)),
		unsafe.Sizeof(counters))
	if ok == 0 {
		return Usage{}
	}
	return Usage{
		RSS:     uint64(counters.WorkingSetSize),
		Private: uint64(counters.PrivateUsage),
		PeakRSS: uint64(counters.PeakWorkingSetSize),
	}
}

// fileTime is a FILETIME, in 100 ns units.
type fileTime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

func (f fileTime) duration() uint64 {
	return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime)
}

var getProcessTimes = kernel32.NewProc("GetProcessTimes")

// cpu returns the process's user and kernel time, in 100 ns units.
func cpu() uint64 {
	var creation, exit, kernel, user fileTime
	proc, _, _ := getCurrentProcess.Call()
	ok, _, _ := getProcessTimes.Call(proc,
		uintptr(unsafe.Pointer(&creation)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0
	}
	return kernel.duration() + user.duration()
}
