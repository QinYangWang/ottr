package media

// bgraToNV12Go converts one BGRA picture to the NV12 the encoders take: height
// rows of luma, then half as many rows of interleaved chroma, BT.601 limited
// range.
//
// Measure before making this cleverer: at 1080p it costs about 5 ms a frame
// and at 4K about 24 ms, which is the reason a 4K recording wants the GPU path
// rather than this one.
func bgraToNV12Go(dst, src []byte, width, height int) {
	for y := 0; y < height; y++ {
		row := src[y*width*4:]
		out := dst[y*width:]
		for x := 0; x < width; x++ {
			b := int(row[x*4])
			g := int(row[x*4+1])
			r := int(row[x*4+2])
			out[x] = byte(((66*r + 129*g + 25*b + 128) >> 8) + 16)
		}
	}
	chroma := width * height
	for y := 0; y < height/2; y++ {
		top := src[(2*y)*width*4:]
		bottom := src[(2*y+1)*width*4:]
		out := dst[chroma+y*width:]
		for x := 0; x < width/2; x++ {
			i := x * 8 // the first pixel of the pair
			b := int(top[i]) + int(bottom[i])
			g := int(top[i+1]) + int(bottom[i+1])
			r := int(top[i+2]) + int(bottom[i+2])
			out[2*x] = byte(((-38*r - 74*g + 112*b + 256) >> 9) + 128)
			out[2*x+1] = byte(((112*r - 94*g - 18*b + 256) >> 9) + 128)
		}
	}
}
