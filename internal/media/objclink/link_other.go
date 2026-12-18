//go:build !darwin || !cgo

// Package objclink carries the Objective-C runtime link flag on macOS cgo
// builds; elsewhere it is empty.
package objclink
