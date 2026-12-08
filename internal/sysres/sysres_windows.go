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
	openProcess       = kernel32.NewProc("OpenProcess")
	closeHandle       = kernel32.NewProc("CloseHandle")
)

const (
	processQueryLimitedInfo = 0x1000
	processVMRead           = 0x0010
)

func openProcessHandle(pid int) uintptr {
	h, _, _ := openProcess.Call(processQueryLimitedInfo|processVMRead, 0, uintptr(pid))
	if h == 0 {
		h, _, _ = openProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	}
	return h
}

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

func processHandle(proc uintptr) Usage {
	counters := memoryCounters{Cb: uint32(unsafe.Sizeof(memoryCounters{}))}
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

func process() Usage {
	proc, _, _ := getCurrentProcess.Call()
	return processHandle(proc)
}

func processByPID(pid int) Usage {
	h := openProcessHandle(pid)
	if h == 0 {
		return Usage{}
	}
	defer closeHandle.Call(h)
	return processHandle(h)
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

func cpuHandle(proc uintptr) uint64 {
	var creation, exit, kernel, user fileTime
	ok, _, _ := getProcessTimes.Call(proc,
		uintptr(unsafe.Pointer(&creation)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0
	}
	return kernel.duration() + user.duration()
}

// cpu returns the process's user and kernel time, in 100 ns units.
func cpu() uint64 {
	proc, _, _ := getCurrentProcess.Call()
	return cpuHandle(proc)
}

func cpuByPID(pid int) uint64 {
	h := openProcessHandle(pid)
	if h == 0 {
		return 0
	}
	defer closeHandle.Call(h)
	return cpuHandle(h)
}
