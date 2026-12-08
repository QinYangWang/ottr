package asr

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync/atomic"

	"ottr/internal/asr/native"
)

const workerEnv = "OTTR_ASR_WORKER"

// workerSupported is set by MaybeRunWorker so only binaries that wire up the
// worker entry point spawn themselves; external test binaries fall back to
// in-process native calls instead of re-executing their own test suite.
var workerSupported atomic.Bool

// defaultWorkerLib remembers the last library path verified by RuntimeStatus so
// callers that create a fresh pool (e.g. recognizeWav) still route through the
// isolated worker without dlopening libonnxruntime in the parent process.
var defaultWorkerLib atomic.Value

func setDefaultWorkerLib(path string) {
	if path != "" {
		defaultWorkerLib.Store(path)
	}
}

func getDefaultWorkerLib() string {
	v, _ := defaultWorkerLib.Load().(string)
	return v
}

// MaybeRunWorker runs the isolated ASR subprocess loop when the current process
// was spawned as a worker. Binaries that use Service call it at the very top of
// main before touching GUI or database state; when it returns true, main exits.
func MaybeRunWorker() bool {
	workerSupported.Store(true)
	if os.Getenv(workerEnv) != "1" {
		return false
	}
	log.SetOutput(os.Stderr)
	serveWorker(os.Stdin, os.Stdout)
	return true
}

func serveWorker(in io.Reader, out io.Writer) {
	r := bufio.NewReaderSize(in, 64*1024)
	w := bufio.NewWriterSize(out, 64*1024)

	var (
		libLoaded bool
		rec       *native.OfflineRecognizer
		modelDir  string
		modelLang string
		embEx     *native.SpeakerExtractor
		embModel  string
		vads      = map[int]*native.VAD{}
		nextVADID = 1
	)
	defer func() {
		for _, v := range vads {
			v.Destroy()
		}
		if embEx != nil {
			embEx.Destroy()
		}
		if rec != nil {
			rec.Destroy()
		}
	}()

	send := func(resp workerResp, floats []float32) bool {
		if err := writeFrame(w, resp, floats); err != nil {
			return false
		}
		return w.Flush() == nil
	}

	if !send(workerResp{Op: opReady}, nil) {
		return
	}

	ensureLib := func(path string) (string, error) {
		if !native.Available {
			return "", native.ErrUnavailable
		}
		if path == "" && libLoaded {
			return "", nil
		}
		v, err := native.Load(path)
		if err != nil {
			return "", err
		}
		libLoaded = true
		return v, nil
	}

	for {
		var req workerReq
		floats, err := readFrame(r, &req)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				log.Printf("asr worker read: %v", err)
			}
			return
		}

		var resp workerResp
		var outFloats []float32

		switch req.Op {
		case opLoadLib:
			v, err := ensureLib(req.LibPath)
			if err != nil {
				resp.Err = err.Error()
			} else {
				resp.Version = v
			}

		case opLoadModel:
			if _, err := ensureLib(req.LibPath); err != nil {
				resp.Err = err.Error()
				break
			}
			if rec != nil && (modelDir != req.Model.Dir || modelLang != req.Language) {
				rec.Destroy()
				rec, modelDir, modelLang = nil, "", ""
			}
			if rec == nil {
				loaded, err := native.NewOfflineRecognizer(req.Model, req.Language, req.Threads)
				if err != nil {
					resp.Err = err.Error()
					break
				}
				rec, modelDir, modelLang = loaded, req.Model.Dir, req.Language
			}

		case opDecodeBatch:
			if rec == nil {
				resp.Err = "asr worker: no model loaded"
				break
			}
			results, err := decodeNativeBatch(rec, req.Rate, req.Language, req.Lengths, floats)
			if err != nil {
				resp.Err = err.Error()
			} else {
				resp.Results = results
			}

		case opVADOpen:
			if _, err := ensureLib(req.LibPath); err != nil {
				resp.Err = err.Error()
				break
			}
			v, err := native.NewVAD(req.VADPath, req.Threshold, req.MinSilence, req.MinSpeech, req.WindowSize)
			if err != nil {
				resp.Err = err.Error()
				break
			}
			id := nextVADID
			nextVADID++
			vads[id] = v
			resp.VADID = id

		case opVADAccept:
			v := vads[req.VADID]
			if v == nil {
				resp.Err = fmt.Sprintf("asr worker: unknown vad %d", req.VADID)
				break
			}
			ws := req.WindowSize
			if ws <= 0 || len(floats)%ws != 0 {
				resp.Err = "asr worker: invalid vad window size"
				break
			}
			n := len(floats) / ws
			speech := make([]bool, n)
			for i := 0; i < n; i++ {
				v.Accept(floats[i*ws : (i+1)*ws])
				speech[i] = v.Speech()
			}
			resp.Speech = speech

		case opVADClose:
			if v := vads[req.VADID]; v != nil {
				v.Destroy()
				delete(vads, req.VADID)
			}

		case opDiarize:
			if _, err := ensureLib(req.LibPath); err != nil {
				resp.Err = err.Error()
				break
			}
			samples := floats
			if req.AudioPath != "" {
				loaded, err := readPCMFloat32File(req.AudioPath)
				if err != nil {
					resp.Err = err.Error()
					break
				}
				samples = loaded
			}
			segs, err := native.Diarize(req.SegModel, req.EmbModel, samples, req.Threads)
			if err != nil {
				resp.Err = err.Error()
			} else {
				resp.Segments = segs
			}

		case opSpeakerEmbed:
			if _, err := ensureLib(req.LibPath); err != nil {
				resp.Err = err.Error()
				break
			}
			if embEx != nil && embModel != req.EmbModel {
				embEx.Destroy()
				embEx, embModel = nil, ""
			}
			if embEx == nil {
				ex, err := native.NewSpeakerExtractor(req.EmbModel, req.Threads)
				if err != nil {
					resp.Err = err.Error()
					break
				}
				embEx, embModel = ex, req.EmbModel
			}
			vec, err := embEx.Compute(floats)
			if err != nil {
				resp.Err = err.Error()
			} else {
				outFloats = vec
			}

		default:
			resp.Err = fmt.Sprintf("asr worker: unknown op %q", req.Op)
		}

		if !send(resp, outFloats) {
			return
		}
	}
}

func decodeNativeBatch(rec *native.OfflineRecognizer, rate int, language string, lengths []int, flat []float32) ([]decodeResult, error) {
	if len(lengths) == 0 {
		return nil, nil
	}
	streams := make([]*native.OfflineStream, len(lengths))
	off := 0
	for i, n := range lengths {
		if n < 0 || off+n > len(flat) {
			for j := 0; j < i; j++ {
				streams[j].Destroy()
			}
			return nil, fmt.Errorf("asr worker: malformed batch slice")
		}
		s := rec.Stream()
		if s == nil {
			for j := 0; j < i; j++ {
				streams[j].Destroy()
			}
			return nil, fmt.Errorf("sherpa-onnx could not open an offline recognition stream")
		}
		if language != "" {
			s.SetOption("language", language)
		}
		s.Accept(rate, flat[off:off+n])
		streams[i] = s
		off += n
	}
	rec.DecodeBatch(streams)

	results := make([]decodeResult, len(streams))
	for i, s := range streams {
		text, tokens, stamps := s.Result()
		results[i] = decodeResult{Text: text, Tokens: tokens, Stamps: stamps}
		s.Destroy()
	}
	return results, nil
}
