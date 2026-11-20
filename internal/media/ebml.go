package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

// Matroska and WebM element ids this reader knows. Anything else is stepped over
// by its size, which is what makes this a metadata reader and not a demuxer.
const (
	ebmlHeader       = 0x1A45DFA3
	ebmlDocType      = 0x4282
	segment          = 0x18538067
	segmentInfo      = 0x1549A966
	timecodeScale    = 0x2AD7B1
	duration         = 0x4489
	tracks           = 0x1654AE6B
	trackEntry       = 0xAE
	trackType        = 0x83
	pixelWidth       = 0xB0
	pixelHeight      = 0xBA
	cluster          = 0x1F43B675
	maxMetadataBytes = 4 << 20
)

// probeMatroska reads what a Matroska or WebM file says about itself: its
// duration and whether it holds pictures and sound. The header, Info and Tracks
// come before the first Cluster, and Clusters are stepped over by size, so the
// cost does not grow with the length of the recording.
func probeMatroska(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()
	info := Info{}
	if st, err := file.Stat(); err == nil {
		info.Size = st.Size()
	}
	br := bufio.NewReaderSize(file, 64<<10)

	id, size, err := readEBMLElement(br)
	if err != nil || id != ebmlHeader {
		return Info{}, fmt.Errorf("media: %s is not a Matroska file", filepath.Base(path))
	}
	header, err := readSlice(br, size)
	if err != nil {
		return Info{}, err
	}
	if err := eachElement(header, func(id uint64, payload []byte) error {
		switch id {
		case ebmlDocType:
			switch string(payload) {
			case "matroska", "webm":
			default:
				return fmt.Errorf("media: %s declares doctype %q", filepath.Base(path), payload)
			}
		}
		return nil
	}); err != nil {
		return Info{}, err
	}

	id, size, err = readEBMLElement(br)
	if err != nil || id != segment {
		return Info{}, fmt.Errorf("media: %s has no segment", filepath.Base(path))
	}
	scale := uint64(1000000) // nanoseconds a timecode tick, by default
	var ticks float64
	for {
		id, size, err = readEBMLElement(br)
		if err == io.EOF {
			break
		}
		if err != nil {
			return Info{}, err
		}
		if size < 0 { // an element of unknown size: nothing after it can be trusted
			break
		}
		switch id {
		case segmentInfo:
			payload, err := readSlice(br, size)
			if err != nil {
				return Info{}, err
			}
			if err := eachElement(payload, func(id uint64, payload []byte) error {
				switch id {
				case timecodeScale:
					scale = elementUint(payload)
				case duration:
					ticks = elementFloat(payload)
				}
				return nil
			}); err != nil {
				return Info{}, err
			}
		case tracks:
			payload, err := readSlice(br, size)
			if err != nil {
				return Info{}, err
			}
			if err := eachElement(payload, func(id uint64, payload []byte) error {
				if id != trackEntry {
					return nil
				}
				return eachElement(payload, func(id uint64, payload []byte) error {
					switch id {
					case trackType:
						switch elementUint(payload) {
						case 1:
							info.HasVideo = true
						case 2:
							info.HasAudio = true
						}
					case pixelWidth:
						info.Width = int(elementUint(payload))
					case pixelHeight:
						info.Height = int(elementUint(payload))
					}
					return nil
				})
			}); err != nil {
				return Info{}, err
			}
		default:
			if _, err := br.Discard(int(size)); err != nil {
				return Info{}, err
			}
		}
	}
	if !info.HasVideo && !info.HasAudio {
		return Info{}, fmt.Errorf("media: %s holds no track this reader saw", filepath.Base(path))
	}
	if ticks > 0 {
		info.DurationMs = int64(ticks*float64(scale)/1e6 + 0.5)
	}
	return info, nil
}

// readEBMLElement reads one element's id and payload size. A negative size means
// unknown, which a live stream's Segment and Clusters may have.
func readEBMLElement(r *bufio.Reader) (id uint64, size int64, err error) {
	id, _, err = readVInt(r, true)
	if err != nil {
		return 0, 0, err
	}
	size, unknown, err := readVIntSize(r)
	if err != nil {
		return 0, 0, err
	}
	if unknown {
		return id, -1, nil
	}
	return id, size, nil
}

// readVInt reads a variable-length integer. With marker set the whole id is
// returned, as element ids are written; without it the size's marker bit is
// cleared, which is how a size becomes a number.
func readVInt(r *bufio.Reader, marker bool) (value uint64, length int, err error) {
	first, err := r.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	if first == 0 {
		return 0, 0, fmt.Errorf("media: EBML integer starts with a zero byte")
	}
	length = 1
	for mask := byte(0x80); mask > 0 && first&mask == 0; mask >>= 1 {
		length++
	}
	if length > 8 {
		return 0, 0, fmt.Errorf("media: EBML integer of %d bytes", length)
	}
	value = uint64(first)
	if !marker {
		value &= uint64(0xFF >> length)
	}
	for i := 1; i < length; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		value = value<<8 | uint64(b)
	}
	return value, length, nil
}

// readVIntSize reads a size, and says whether it is the "unknown" encoding of all
// one bits.
func readVIntSize(r *bufio.Reader) (size int64, unknown bool, err error) {
	first, err := r.ReadByte()
	if err != nil {
		return 0, false, err
	}
	if first == 0 {
		return 0, false, fmt.Errorf("media: EBML size starts with a zero byte")
	}
	length := 1
	mask := byte(0x80)
	for mask > 0 && first&mask == 0 {
		length++
		mask >>= 1
	}
	if length > 8 {
		return 0, false, fmt.Errorf("media: EBML size of %d bytes", length)
	}
	value := uint64(first & byte(0xFF>>length))
	allOnes := first&byte(0xFF>>length) == byte(0xFF>>length)
	for i := 1; i < length; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, false, err
		}
		value = value<<8 | uint64(b)
		allOnes = allOnes && b == 0xFF
	}
	return int64(value), allOnes, nil
}

// readSlice reads a bounded payload: metadata elements are small, and a huge one
// means the file is not what it claims.
func readSlice(r *bufio.Reader, size int64) ([]byte, error) {
	if size < 0 || size > maxMetadataBytes {
		return nil, fmt.Errorf("media: EBML element of %d bytes is not metadata", size)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// eachElement walks the children of one payload.
func eachElement(data []byte, fn func(id uint64, payload []byte) error) error {
	r := bufio.NewReaderSize(bytes.NewReader(data), len(data)+1)
	for {
		id, size, err := readEBMLElement(r)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if size < 0 || size > int64(r.Buffered()) {
			// Read what is there rather than trusting a size past the payload.
			size = int64(r.Buffered())
		}
		payload, err := readSlice(r, size)
		if err != nil {
			return err
		}
		if err := fn(id, payload); err != nil {
			return err
		}
	}
}

func elementUint(payload []byte) uint64 {
	var v uint64
	for _, b := range payload {
		v = v<<8 | uint64(b)
	}
	return v
}

func elementFloat(payload []byte) float64 {
	switch len(payload) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(payload)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(payload))
	}
	return 0
}
