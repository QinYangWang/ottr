package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

type OutputDevice struct {
	ID      string
	Name    string
	Default bool
}

func decodeWAVPCM(wav []byte) ([]float32, int, int, error) {
	u := binary.LittleEndian
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, 0, 0, errors.New("expected RIFF WAV audio")
	}
	end := uint64(u.Uint32(wav[4:])) + 8
	if end < 12 || end > uint64(len(wav)) {
		return nil, 0, 0, errors.New("invalid WAV size")
	}
	var format, data []byte
	for offset := uint64(12); offset < end; {
		if end-offset < 8 {
			return nil, 0, 0, errors.New("truncated WAV chunk")
		}
		size := uint64(u.Uint32(wav[offset+4:]))
		start := offset + 8
		next := start + size + size%2
		if next > end {
			return nil, 0, 0, errors.New("truncated WAV chunk")
		}
		switch string(wav[offset : offset+4]) {
		case "fmt ":
			format = wav[start : start+size]
		case "data":
			data = wav[start : start+size]
		}
		offset = next
	}
	if len(format) < 16 || len(data) == 0 {
		return nil, 0, 0, errors.New("WAV is missing a format or audio data")
	}
	tag, bits := u.Uint16(format), int(u.Uint16(format[14:]))
	if tag == 0xfffe {
		if len(format) < 40 || u.Uint16(format[16:]) < 22 ||
			string(format[26:40]) != "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71" {
			return nil, 0, 0, errors.New("unsupported extensible WAV format")
		}
		tag = u.Uint16(format[24:])
	}
	if !(tag == 1 && (bits == 16 || bits == 24 || bits == 32) || tag == 3 && bits == 32) {
		return nil, 0, 0, fmt.Errorf("unsupported WAV format %d (%d bit)", tag, bits)
	}
	rate, channels, stride := int(u.Uint32(format[4:])), int(u.Uint16(format[2:])), bits/8
	block := channels * stride
	if rate <= 0 || block == 0 || int(u.Uint16(format[12:])) != block || len(data)%block != 0 {
		return nil, 0, 0, errors.New("invalid WAV sample rate or frame size")
	}
	pcm := make([]float32, len(data)/stride)
	for i := range pcm {
		b := data[i*stride:]
		switch {
		case tag == 3:
			v := float64(math.Float32frombits(u.Uint32(b)))
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				pcm[i] = float32(max(-1, min(1, v)))
			}
		case bits == 16:
			pcm[i] = float32(int16(u.Uint16(b))) / (1 << 15)
		case bits == 24:
			v := int32(uint32(b[0])<<8 | uint32(b[1])<<16 | uint32(b[2])<<24)
			pcm[i] = float32(v) / (1 << 31)
		default:
			pcm[i] = float32(int32(u.Uint32(b))) / (1 << 31)
		}
	}
	return pcm, rate, channels, nil
}

func adaptOutputPCM(src []float32, rate, channels, outRate, outChannels int) ([]float32, error) {
	if rate == outRate && channels == outChannels {
		return src, nil
	}
	frames := len(src) / channels
	count := math.Ceil(float64(frames) * float64(outRate) / float64(rate))
	if count*float64(outChannels) > float64(max(len(src), 16<<20)) {
		return nil, errors.New("resampled WAV exceeds the playback size limit")
	}
	out := make([]float32, int(count)*outChannels)
	for frame := range int(count) {
		pos := float64(frame) * float64(rate) / float64(outRate)
		a, b := min(int(pos), frames-1), min(int(pos)+1, frames-1)
		f := float32(pos - math.Floor(pos))
		for ch := range outChannels {
			var v float32
			switch {
			case outChannels == 1:
				for k := range channels {
					v += src[a*channels+k]*(1-f) + src[b*channels+k]*f
				}
				v /= float32(channels)
			case channels == 1 || ch < channels:
				k := min(ch, channels-1)
				v = src[a*channels+k]*(1-f) + src[b*channels+k]*f
			}
			out[frame*outChannels+ch] = v
		}
	}
	return out, nil
}
