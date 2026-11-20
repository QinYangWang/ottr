// Package media probes media files without running anything for the formats
// this package can read itself.
package media

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Eyevinn/mp4ff/mp4"
)

// Info is what a probe reports about a media file.
type Info struct {
	DurationMs int64
	Width      int
	Height     int
	Size       int64
	HasAudio   bool
	HasVideo   bool
}

// Probe reports what a file holds. MP4, MOV and M4A are read as boxes, WAV and
// MP3 as headers, in Go; the containers this package cannot read — MKV and
// WebM — still ask ffprobe, and fail with a clear error when it is missing.
func Probe(ctx context.Context, path string) (Info, error) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	switch ext {
	case "mp4", "mov", "m4a", "m4v":
		info, err := probeMP4(path)
		if err == nil {
			return info, nil
		}
		// A fragmented or damaged box layout is still worth asking ffprobe
		// about, when it is installed.
		if info2, ferr := probeFFprobe(ctx, path); ferr == nil {
			return info2, nil
		}
		return Info{}, err
	case "wav":
		return probeWAV(path)
	case "mp3":
		return probeMP3(path)
	default:
		return probeFFprobe(ctx, path)
	}
}

// probeMP4 reads the movie header and the tracks.
func probeMP4(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	f, err := mp4.DecodeFile(file)
	if err != nil {
		return Info{}, fmt.Errorf("media: %s is not readable as MP4: %w", filepath.Base(path), err)
	}
	moov := f.Moov
	if moov == nil && f.Init != nil {
		moov = f.Init.Moov
	}
	if moov == nil {
		return Info{}, fmt.Errorf("media: %s has no movie header", filepath.Base(path))
	}
	info := Info{}
	if st, err := file.Stat(); err == nil {
		info.Size = st.Size()
	}
	longest := 0.0
	for _, trak := range moov.Traks {
		seconds := 0.0
		if mdhd := trak.Mdia.Mdhd; mdhd != nil && mdhd.Timescale > 0 {
			seconds = float64(mdhd.Duration) / float64(mdhd.Timescale)
		}
		switch trak.Mdia.Hdlr.HandlerType {
		case "vide":
			info.HasVideo = true
			if !info.HasVideo || info.Width == 0 {
				info.Width = int(trak.Tkhd.Width >> 16)
				info.Height = int(trak.Tkhd.Height >> 16)
			}
		case "soun":
			info.HasAudio = true
		}
		if seconds > longest {
			longest = seconds
		}
	}
	if longest == 0 && moov.Mvhd.Timescale > 0 {
		longest = float64(moov.Mvhd.Duration) / float64(moov.Mvhd.Timescale)
	}
	info.DurationMs = int64(longest*1000 + 0.5)
	if !info.HasVideo && !info.HasAudio {
		return Info{}, fmt.Errorf("media: %s holds no track", filepath.Base(path))
	}
	return info, nil
}

// probeWAV reads the RIFF header: the format chunk for the sample rate and the
// data chunk for the length.
func probeWAV(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return Info{}, err
	}
	head := make([]byte, 12)
	if _, err := io.ReadFull(file, head); err != nil {
		return Info{}, err
	}
	if string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return Info{}, fmt.Errorf("media: %s is not a WAV", filepath.Base(path))
	}
	info := Info{Size: st.Size(), HasAudio: true}
	var bytesPerSecond uint32
	offset := int64(12)
	for offset+8 <= st.Size() {
		header := make([]byte, 8)
		if _, err := file.ReadAt(header, offset); err != nil {
			break
		}
		id := string(header[0:4])
		size := int64(binary.LittleEndian.Uint32(header[4:]))
		body := offset + 8
		switch id {
		case "fmt ":
			format := make([]byte, 16)
			if _, err := file.ReadAt(format, body); err != nil {
				break
			}
			bytesPerSecond = binary.LittleEndian.Uint32(format[8:])
		case "data":
			if bytesPerSecond > 0 {
				info.DurationMs = size * 1000 / int64(bytesPerSecond)
			}
			return info, nil
		}
		if size < 0 {
			break
		}
		offset = body + size + size%2 // chunks are word aligned
	}
	return info, nil
}

// probeMP3 walks the frames: VBR files have no header that says their length,
// and a frame walk of a four-hour file is a few milliseconds of work.
func probeMP3(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return Info{}, err
	}
	info := Info{Size: st.Size(), HasAudio: true}
	offset := int64(0)
	head := make([]byte, 10)
	if n, _ := file.ReadAt(head, 0); n >= 10 && string(head[0:3]) == "ID3" {
		size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		offset = 10 + size
	}
	var frames int64
	var seconds float64
	buf := make([]byte, 4)
	for offset+4 <= st.Size() && frames < 4_000_000 {
		if _, err := file.ReadAt(buf, offset); err != nil {
			break
		}
		bitrate, rate, length, ok := mp3Frame(buf)
		if !ok {
			offset++ // resynchronize, as a player would
			continue
		}
		seconds += 1152 / float64(rate)
		frames++
		offset += int64(length)
		_ = bitrate
	}
	if frames == 0 {
		return Info{}, fmt.Errorf("media: %s has no MP3 frames", filepath.Base(path))
	}
	info.DurationMs = int64(seconds * 1000)
	return info, nil
}

// mp3Frame reads one MPEG audio frame header: its sample rate and length.
func mp3Frame(b []byte) (bitrate, rate, length int, ok bool) {
	if b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return 0, 0, 0, false
	}
	version := (b[1] >> 3) & 3 // 3: MPEG 1, 2: MPEG 2, 0: MPEG 2.5
	layer := (b[1] >> 1) & 3   // 1: layer III
	if version == 1 || layer == 0 {
		return 0, 0, 0, false
	}
	bitrates := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	idx := int(b[2] >> 4)
	if idx == 0 || idx == 15 {
		return 0, 0, 0, false
	}
	bitrate = bitrates[idx] * 1000
	rates := [4]int{44100, 48000, 32000, 0}
	rate = rates[(b[2]>>2)&3]
	if rate == 0 {
		return 0, 0, 0, false
	}
	switch version {
	case 2: // MPEG 2
		bitrate /= 2
		rate /= 2
	case 0: // MPEG 2.5
		bitrate /= 4
		rate /= 4
	}
	padding := int((b[2] >> 1) & 1)
	if layer == 1 { // layer III
		length = 144*bitrate/rate + padding
	} else {
		length = 144*bitrate/rate + padding
	}
	return bitrate, rate, length, length > 4
}

// errNoProbe says a container needs a prober this build does not carry.
var errNoProbe = errors.New("media: this container needs ffprobe")
