//go:build windows

package media

import "syscall"

// toUTF16 is the Windows path encoding, with the terminator the API expects.
func toUTF16(path string) []uint16 {
	p, err := syscall.UTF16FromString(path)
	if err != nil {
		return nil
	}
	return p
}
