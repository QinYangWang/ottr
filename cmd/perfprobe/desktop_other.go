//go:build !windows

package main

// desktop reports no size where the platform does not offer one.
func desktop() (int, int) { return 0, 0 }
