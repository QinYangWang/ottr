//go:build windows

package sysres

var (
	getProcessHeap           = kernel32.NewProc("GetProcessHeap")
	heapCompact              = kernel32.NewProc("HeapCompact")
	setProcessWorkingSetSize = kernel32.NewProc("SetProcessWorkingSetSize")
)

func trimOSMemory() {
	if heap, _, _ := getProcessHeap.Call(); heap != 0 {
		heapCompact.Call(heap, 0)
	}
	if proc, _, _ := getCurrentProcess.Call(); proc != 0 {
		const trimAll = ^uintptr(0)
		setProcessWorkingSetSize.Call(proc, trimAll, trimAll)
	}
}
