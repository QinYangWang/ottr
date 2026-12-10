//go:build darwin

package sysres

import (
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// rusageInfoV2 mirrors struct rusage_info_v2 from <sys/resource.h>.
type rusageInfoV2 struct {
	UUID                [16]byte
	UserTime            uint64
	SystemTime          uint64
	PkgIdleWkups        uint64
	InterruptWkups      uint64
	Pageins             uint64
	WiredSize           uint64
	ResidentSize        uint64
	PhysFootprint       uint64
	ProcStartAbstime    uint64
	ProcExitAbstime     uint64
	ChildUserTime       uint64
	ChildSystemTime     uint64
	ChildPkgIdleWkups   uint64
	ChildInterruptWkups uint64
	ChildPageins        uint64
	ChildElapsedAbstime uint64
	DiskioBytesread     uint64
	DiskioByteswritten  uint64
}

const rusageInfoV2Flavor = 2

var (
	libprocOnce   sync.Once
	procPidRusage uintptr
	timebaseNumer uint64 = 1
	timebaseDenom uint64 = 1
)

// loadLibproc resolves proc_pid_rusage and the mach timebase from libSystem
// through purego, so the package stays cgo-free.
func loadLibproc() {
	libprocOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if fn, err := purego.Dlsym(lib, "mach_timebase_info"); err == nil {
			var tb struct{ Numer, Denom uint32 }
			if r, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(&tb))); r == 0 && tb.Numer > 0 && tb.Denom > 0 {
				timebaseNumer, timebaseDenom = uint64(tb.Numer), uint64(tb.Denom)
			}
		}
		if fn, err := purego.Dlsym(lib, "proc_pid_rusage"); err == nil {
			procPidRusage = fn
		}
	})
}

func rusageByPID(pid int) (rusageInfoV2, bool) {
	loadLibproc()
	var info rusageInfoV2
	if procPidRusage == 0 {
		return info, false
	}
	r, _, _ := purego.SyscallN(procPidRusage, uintptr(pid), rusageInfoV2Flavor, uintptr(unsafe.Pointer(&info)))
	return info, int32(r) == 0
}

// usageOf reports phys_footprint as RSS: it is the "Memory" column Activity
// Monitor shows, and unlike resident_size it excludes shared framework pages.
func usageOf(pid int) Usage {
	info, ok := rusageByPID(pid)
	if !ok {
		return Usage{}
	}
	return Usage{RSS: info.PhysFootprint, Private: info.PhysFootprint, PeakRSS: info.PhysFootprint}
}

func process() Usage { return usageOf(os.Getpid()) }

func processByPID(pid int) Usage { return usageOf(pid) }

// cpuOf converts mach absolute time to 100 ns units.
func cpuOf(pid int) uint64 {
	info, ok := rusageByPID(pid)
	if !ok {
		return 0
	}
	ns := (info.UserTime + info.SystemTime) * timebaseNumer / timebaseDenom
	return ns / 100
}

func cpu() uint64 { return cpuOf(os.Getpid()) }

func cpuByPID(pid int) uint64 { return cpuOf(pid) }
