//go:build !windows

package sysres

import (
	"os"
	"strconv"
	"strings"
)

// process reads VmRSS and VmSize from /proc, where the platform has it.
func process() Usage {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return Usage{}
	}
	usage := Usage{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "VmRSS:":
			usage.RSS = kb << 10
			usage.PeakRSS = usage.RSS
		case "VmSize:":
			usage.Private = kb << 10
		}
	}
	return usage
}

// cpu returns the process's user and kernel time, in 100 ns units.
func cpu() uint64 {
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 15 {
		return 0
	}
	user, _ := strconv.ParseUint(fields[13], 10, 64) // clock ticks
	system, _ := strconv.ParseUint(fields[14], 10, 64)
	const ticksPerSecond = 100 // Linux USER_HZ
	return (user + system) * (10_000_000 / ticksPerSecond)
}
