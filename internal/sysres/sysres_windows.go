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
