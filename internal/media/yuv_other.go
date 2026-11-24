//go:build !windows || !cgo

package media

// bgraToNV12 converts a picture on the frame path: in Go where there is no C
// conversion to call.
func bgraToNV12(dst, src []byte, width, height int) { bgraToNV12Go(dst, src, width, height) }
