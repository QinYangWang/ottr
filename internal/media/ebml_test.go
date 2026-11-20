package media

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// ebmlElem builds one element: its id bytes, the shortest size that covers the
// payload, then the payload.
func ebmlElem(id []byte, payload ...[]byte) []byte {
	body := join(payload)
	out := append([]byte{}, id...)
	switch {
	case len(body) < 0x7F:
		out = append(out, 0x80|byte(len(body)))
	case len(body) < 0x3FFF:
		out = append(out, 0x40|byte(len(body)>>8), byte(len(body)))
	default:
		out = append(out, 0x20|byte(len(body)>>16), byte(len(body)>>8), byte(len(body)))
	}
	return append(out, body...)
}

func join(parts [][]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func ebmlUint(v int64) []byte {
	var b []byte
	for v > 0 {
		b = append([]byte{byte(v)}, b...)
		v >>= 8
	}
	if len(b) == 0 {
		b = []byte{0}
	}
	return b
}

// makeMatroska writes a WebM whose header, Info, Tracks and one Cluster are the
// only things a metadata reader should need to read.
func makeMatroska(t *testing.T) string {
	t.Helper()
	header := ebmlElem([]byte{0x1A, 0x45, 0xDF, 0xA3}, ebmlElem([]byte{0x42, 0x82}, []byte("webm")))
	info := ebmlElem([]byte{0x15, 0x49, 0xA9, 0x66},
		ebmlElem([]byte{0x2A, 0xD7, 0xB1}, ebmlUint(1000000)),
		ebmlElem([]byte{0x44, 0x89}, func() []byte {
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], math.Float64bits(2500)) // 2.5 s of ticks
			return b[:]
		}()),
	)
	video := ebmlElem([]byte{0xAE},
		ebmlElem([]byte{0x83}, ebmlUint(1)),
		ebmlElem([]byte{0xB0}, ebmlUint(640)),
		ebmlElem([]byte{0xBA}, ebmlUint(360)),
	)
	audio := ebmlElem([]byte{0xAE}, ebmlElem([]byte{0x83}, ebmlUint(2)))
	tracks := ebmlElem([]byte{0x16, 0x54, 0xAE, 0x6B}, video, audio)
	cluster := ebmlElem([]byte{0x1F, 0x43, 0xB6, 0x75}, []byte{0, 0, 0, 0, 0, 0, 0, 0})
	segment := ebmlElem([]byte{0x18, 0x53, 0x80, 0x67}, info, tracks, cluster)

	path := filepath.Join(t.TempDir(), "clip.webm")
	if err := os.WriteFile(path, append(header, segment...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A WebM's length, size and tracks come out of its EBML, with nothing run.
func TestProbeReadsWebM(t *testing.T) {
	path := makeMatroska(t)
	info, err := Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Fatalf("tracks = video %v audio %v", info.HasVideo, info.HasAudio)
	}
	if info.Width != 640 || info.Height != 360 {
		t.Fatalf("size = %dx%d, want 640x360", info.Width, info.Height)
	}
	if info.DurationMs != 2500 {
		t.Fatalf("duration = %dms, want 2500", info.DurationMs)
	}
	if st, err := os.Stat(path); err != nil || info.Size != st.Size() {
		t.Fatalf("size = %d, file is %v (%v)", info.Size, st, err)
	}
}

// A file that only claims to be Matroska is refused, not guessed at.
func TestProbeRefusesWhatItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lies.webm")
	if err := os.WriteFile(path, []byte("this is not EBML at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), path); err == nil {
		t.Fatal("a file that is not EBML was read as one")
	}
	zip := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(zip, []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), zip); err == nil {
		t.Fatal("a container this build does not read was accepted")
	}
}
