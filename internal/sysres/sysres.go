// Package sysres reports what this process costs the system: its resident and
// private memory. Go's own heap metrics cannot see a C library's arenas, and
// Media Foundation and onnxruntime both hold a lot of them, so a measurement
// that only asks the Go runtime will miss the larger half.
package sysres

// Usage is one reading of the process's memory, in bytes.
type Usage struct {
	// RSS is the resident set: memory backed by physical pages right now.
	// This is what a task manager column called "working set" shows.
	RSS uint64
	// Private is the memory committed to this process alone, whether it is
	// resident or not: reservations from onnxruntime or a graphics driver show
	// up here and not in RSS.
	Private uint64
	// PeakRSS is the largest resident set this process has reached.
	PeakRSS uint64
}

// Process reads this process's memory.
func Process() Usage { return process() }

// ProcessByPID reads another process's memory, or zero when unavailable.
func ProcessByPID(pid int) Usage {
	if pid <= 0 {
		return Usage{}
	}
	return processByPID(pid)
}

// CPUTime is the processor time this process has used, user and system
// together: the number a task manager column called "CPU time" shows, and the
// one to compare before and after an optimisation.
func CPUTime() uint64 { return cpu() }

// CPUTimeByPID reads another process's user and system CPU time in 100 ns
// units, or 0 when unavailable.
func CPUTimeByPID(pid int) uint64 {
	if pid <= 0 {
		return 0
	}
	return cpuByPID(pid)
}
