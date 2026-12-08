package asr

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

const (
	opReady        = "ready"
	opLoadLib      = "load_lib"
	opLoadModel    = "load_model"
	opDecodeBatch  = "decode_batch"
	opVADOpen      = "vad_open"
	opVADAccept    = "vad_accept"
	opVADClose     = "vad_close"
	opDiarize      = "diarize"
	opSpeakerEmbed = "speaker_embed"

	maxWorkerMetaBytes  = 16 << 20  // 16 MB JSON metadata cap
	maxWorkerAudioBytes = 512 << 20 // 512 MB raw float32 audio cap (~2.2 hours at 16 kHz)
)

type decodeResult struct {
	Text   string    `json:"text,omitempty"`
	Tokens []string  `json:"tokens,omitempty"`
	Stamps []float64 `json:"stamps,omitempty"`
}

type workerReq struct {
	Op         string          `json:"op"`
	LibPath    string          `json:"libPath,omitempty"`
	Model      models.ASRModel `json:"model,omitempty"`
	Language   string          `json:"language,omitempty"`
	Threads    int             `json:"threads,omitempty"`
	Rate       int             `json:"rate,omitempty"`
	Lengths    []int           `json:"lengths,omitempty"`
	VADID      int             `json:"vadID,omitempty"`
	VADPath    string          `json:"vadPath,omitempty"`
	Threshold  float32         `json:"threshold,omitempty"`
	MinSilence float32         `json:"minSilence,omitempty"`
	MinSpeech  float32         `json:"minSpeech,omitempty"`
	WindowSize int             `json:"windowSize,omitempty"`
	SegModel   string          `json:"segModel,omitempty"`
	EmbModel   string          `json:"embModel,omitempty"`
	AudioPath  string          `json:"audioPath,omitempty"`
}

type workerResp struct {
	Op       string                  `json:"op,omitempty"`
	Err      string                  `json:"err,omitempty"`
	Version  string                  `json:"version,omitempty"`
	Results  []decodeResult          `json:"results,omitempty"`
	VADID    int                     `json:"vadID,omitempty"`
	Speech   []bool                  `json:"speech,omitempty"`
	Segments []native.SpeakerSegment `json:"segments,omitempty"`
}

// writeFrame writes one length-prefixed RPC message: 4-byte meta length,
// 4-byte float payload byte length, JSON metadata, and raw little-endian
// float32 samples.
func writeFrame(w io.Writer, meta any, floats []float32) error {
	mb, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if len(mb) > maxWorkerMetaBytes {
		return fmt.Errorf("asr worker: metadata too large (%d bytes)", len(mb))
	}
	dataBytes := len(floats) * 4
	if dataBytes > maxWorkerAudioBytes {
		return fmt.Errorf("asr worker: audio payload too large (%d bytes)", dataBytes)
	}
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:4], uint32(len(mb)))
	binary.BigEndian.PutUint32(hdr[4:8], uint32(dataBytes))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if _, err := w.Write(mb); err != nil {
		return err
	}
	if len(floats) == 0 {
		return nil
	}
	buf := make([]byte, 32768)
	for off := 0; off < len(floats); {
		n := min(len(floats)-off, len(buf)/4)
		for i := 0; i < n; i++ {
			binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(floats[off+i]))
		}
		if _, err := w.Write(buf[:n*4]); err != nil {
			return err
		}
		off += n
	}
	return nil
}

// readFrame reads one length-prefixed RPC message written by writeFrame.
func readFrame(r io.Reader, meta any) ([]float32, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	metaLen := binary.BigEndian.Uint32(hdr[0:4])
	dataLen := binary.BigEndian.Uint32(hdr[4:8])
	if metaLen > maxWorkerMetaBytes {
		return nil, fmt.Errorf("asr worker: metadata frame too large (%d bytes)", metaLen)
	}
	if dataLen > maxWorkerAudioBytes || dataLen%4 != 0 {
		return nil, fmt.Errorf("asr worker: invalid audio payload length (%d bytes)", dataLen)
	}
	mb := make([]byte, metaLen)
	if _, err := io.ReadFull(r, mb); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(mb, meta); err != nil {
		return nil, err
	}
	if dataLen == 0 {
		return nil, nil
	}
	floats := make([]float32, dataLen/4)
	buf := make([]byte, min(int(dataLen), 32768))
	for off := 0; off < len(floats); {
		n := min(len(floats)-off, len(buf)/4)
		if _, err := io.ReadFull(r, buf[:n*4]); err != nil {
			return nil, err
		}
		for i := 0; i < n; i++ {
			floats[off+i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
		}
		off += n
	}
	return floats, nil
}
