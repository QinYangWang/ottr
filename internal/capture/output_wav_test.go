package capture

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

func outputWAV(tag, bits, channels uint16, data []byte) []byte {
	u := binary.LittleEndian
	wav := []byte("RIFF\x00\x00\x00\x00WAVEJUNK\x01\x00\x00\x00x\x00fmt ")
	wav = u.AppendUint32(wav, 16)
	wav = u.AppendUint16(wav, tag)
	wav = u.AppendUint16(wav, channels)
	wav = u.AppendUint32(wav, 24000)
	block := channels * (bits / 8)
	wav = u.AppendUint32(wav, 24000*uint32(block))
	wav = u.AppendUint16(wav, block)
	wav = u.AppendUint16(wav, bits)
	wav = append(wav, "data"...)
	wav = u.AppendUint32(wav, uint32(len(data)))
	wav = append(wav, data...)
	if len(data)%2 != 0 {
		wav = append(wav, 0)
	}
	u.PutUint32(wav[4:], uint32(len(wav)-8))
	return wav
}

func TestDecodeWAVFormats(t *testing.T) {
	u := binary.LittleEndian
	floats := u.AppendUint32(nil, math.Float32bits(-0.5))
	floats = u.AppendUint32(floats, math.Float32bits(0.25))
	for _, tc := range []struct {
		name      string
		tag, bits uint16
		data      []byte
	}{
		{"PCM16", 1, 16, []byte{0, 0xc0, 0, 0x20}},
		{"PCM24", 1, 24, []byte{0, 0, 0xc0, 0, 0, 0x20}},
		{"PCM32", 1, 32, []byte{0, 0, 0, 0xc0, 0, 0, 0, 0x20}},
		{"Float32", 3, 32, floats},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pcm, rate, channels, err := decodeWAVPCM(outputWAV(tc.tag, tc.bits, 2, tc.data))
			if err != nil || rate != 24000 || channels != 2 || !slices.Equal(pcm, []float32{-0.5, 0.25}) {
				t.Fatalf("decoded pcm=%v rate=%d channels=%d err=%v", pcm, rate, channels, err)
			}
		})
	}
}

func TestDecodeWAVRejectsInvalidInput(t *testing.T) {
	valid := outputWAV(1, 24, 1, []byte{0, 0, 0})
	for _, tc := range []struct {
		name string
		wav  []byte
	}{
		{"empty", nil},
		{"empty data", outputWAV(1, 16, 1, nil)},
		{"partial stereo frame", outputWAV(1, 16, 2, []byte{0, 0})},
		{"truncated chunk padding", valid[:len(valid)-1]},
		{"unsupported encoding", outputWAV(6, 16, 1, []byte{0, 0})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := decodeWAVPCM(tc.wav); err == nil {
				t.Fatal("invalid WAV accepted")
			}
		})
	}
}

func TestDecodeWAVResampleAndAdaptChannels(t *testing.T) {
	got, err := adaptOutputPCM([]float32{0, 1}, 24000, 1, 48000, 2)
	if err != nil || !slices.Equal(got, []float32{0, 0, .5, .5, 1, 1, 1, 1}) {
		t.Fatalf("resampled mono to stereo = %v, %v", got, err)
	}
	got, err = adaptOutputPCM([]float32{0, 1, -1, 1}, 48000, 2, 48000, 1)
	if err != nil || !slices.Equal(got, []float32{.5, 0}) {
		t.Fatalf("downmixed stereo = %v, %v", got, err)
	}
	if _, err := adaptOutputPCM([]float32{1}, 1, 1, 768000, 64); err == nil {
		t.Fatal("oversized resample accepted")
	}
}
