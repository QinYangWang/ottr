package asr

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// recognizer decodes one or more 16 kHz audio pieces in a single batch.
type recognizer interface {
	DecodeBatch(rate int, language string, pieces [][]float32) ([]decodeResult, error)
}

// voiceDetector classifies contiguous 512-sample windows as speech or silence.
type voiceDetector interface {
	Accept(windows []float32) ([]bool, error)
	Close()
}

// workerClient owns one isolated ASR worker subprocess and serializes RPC
// calls over its stdin/stdout pipes. Closing it terminates the child so the OS
// reclaims all ONNX Runtime and model memory immediately.
type workerClient struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	w      *bufio.Writer
	r      *bufio.Reader
	done   chan struct{}
	closed bool
}

func startWorker() (*workerClient, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("asr worker: executable: %w", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), workerEnv+"=1")
	cmd.Stderr = os.Stderr
	configureWorkerCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("asr worker: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("asr worker: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, fmt.Errorf("asr worker: start: %w", err)
	}
	c := &workerClient{
		cmd:   cmd,
		stdin: stdin,
		w:     bufio.NewWriterSize(stdin, 64*1024),
		r:     bufio.NewReaderSize(stdout, 64*1024),
		done:  make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()

	var ready workerResp
	if _, err := readFrame(c.r, &ready); err != nil {
		c.close()
		return nil, fmt.Errorf("asr worker: handshake: %w", err)
	}
	if ready.Op != opReady {
		c.close()
		return nil, fmt.Errorf("asr worker: unexpected handshake %q", ready.Op)
	}
	return c, nil
}

func (c *workerClient) call(req workerReq, floats []float32) (workerResp, []float32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return workerResp{}, nil, errors.New("asr worker: closed")
	}
	if err := writeFrame(c.w, req, floats); err != nil {
		return workerResp{}, nil, fmt.Errorf("asr worker: send %s: %w", req.Op, err)
	}
	if err := c.w.Flush(); err != nil {
		return workerResp{}, nil, fmt.Errorf("asr worker: flush %s: %w", req.Op, err)
	}
	var resp workerResp
	outFloats, err := readFrame(c.r, &resp)
	if err != nil {
		return workerResp{}, nil, fmt.Errorf("asr worker: recv %s: %w", req.Op, err)
	}
	if resp.Err != "" {
		return resp, outFloats, errors.New(resp.Err)
	}
	return resp, outFloats, nil
}

func (c *workerClient) alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

// pid returns the worker subprocess PID for diagnostics and tests.
func (c *workerClient) pid() int {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

func (c *workerClient) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	_ = c.stdin.Close()
	c.mu.Unlock()

	select {
	case <-c.done:
		return
	case <-time.After(2 * time.Second):
	}
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	<-c.done
}

func (c *workerClient) loadLib(libPath string) (string, error) {
	resp, _, err := c.call(workerReq{Op: opLoadLib, LibPath: libPath}, nil)
	return resp.Version, err
}

func (c *workerClient) loadModel(libPath string, mdl models.ASRModel, language string, threads int) error {
	_, _, err := c.call(workerReq{Op: opLoadModel, LibPath: libPath, Model: mdl, Language: language, Threads: threads}, nil)
	return err
}

func (c *workerClient) DecodeBatch(rate int, language string, pieces [][]float32) ([]decodeResult, error) {
	if len(pieces) == 0 {
		return nil, nil
	}
	total := 0
	lengths := make([]int, len(pieces))
	for i, p := range pieces {
		lengths[i] = len(p)
		total += len(p)
	}
	flat := make([]float32, 0, total)
	for _, p := range pieces {
		flat = append(flat, p...)
	}
	resp, _, err := c.call(workerReq{Op: opDecodeBatch, Rate: rate, Language: language, Lengths: lengths}, flat)
	if err != nil {
		return nil, err
	}
	return resp.Results, nil
}

func (c *workerClient) openVAD(libPath, vadPath string, threshold, minSilence, minSpeech float32, windowSize int) (voiceDetector, error) {
	resp, _, err := c.call(workerReq{
		Op:         opVADOpen,
		LibPath:    libPath,
		VADPath:    vadPath,
		Threshold:  threshold,
		MinSilence: minSilence,
		MinSpeech:  minSpeech,
		WindowSize: windowSize,
	}, nil)
	if err != nil {
		return nil, err
	}
	return &workerVAD{client: c, id: resp.VADID, windowSize: windowSize}, nil
}

func (c *workerClient) diarize(libPath, segModel, embModel string, samples []float32, threads int) ([]native.SpeakerSegment, error) {
	resp, _, err := c.call(workerReq{Op: opDiarize, LibPath: libPath, SegModel: segModel, EmbModel: embModel, Threads: threads}, samples)
	return resp.Segments, err
}

func (c *workerClient) diarizeFile(libPath, segModel, embModel, audioPath string, threads int) ([]native.SpeakerSegment, error) {
	resp, _, err := c.call(workerReq{Op: opDiarize, LibPath: libPath, SegModel: segModel, EmbModel: embModel, AudioPath: audioPath, Threads: threads}, nil)
	return resp.Segments, err
}

func (c *workerClient) speakerEmbedding(libPath, embModel string, samples []float32, threads int) ([]float32, error) {
	_, vec, err := c.call(workerReq{Op: opSpeakerEmbed, LibPath: libPath, EmbModel: embModel, Threads: threads}, samples)
	return vec, err
}

type workerVAD struct {
	client     *workerClient
	id         int
	windowSize int
	closed     bool
}

func (v *workerVAD) Accept(windows []float32) ([]bool, error) {
	if v.closed || len(windows) == 0 {
		return nil, nil
	}
	resp, _, err := v.client.call(workerReq{
		Op:         opVADAccept,
		VADID:      v.id,
		WindowSize: v.windowSize,
	}, windows)
	return resp.Speech, err
}

func (v *workerVAD) Close() {
	if v.closed {
		return
	}
	v.closed = true
	_, _, _ = v.client.call(workerReq{Op: opVADClose, VADID: v.id}, nil)
}

// inProcessRecognizer adapts native.OfflineRecognizer when the binary did not
// opt into worker mode (e.g. external package tests).
type inProcessRecognizer struct {
	rec *native.OfflineRecognizer
}

func (r inProcessRecognizer) DecodeBatch(rate int, language string, pieces [][]float32) ([]decodeResult, error) {
	lengths := make([]int, len(pieces))
	total := 0
	for i, p := range pieces {
		lengths[i] = len(p)
		total += len(p)
	}
	flat := make([]float32, 0, total)
	for _, p := range pieces {
		flat = append(flat, p...)
	}
	return decodeNativeBatch(r.rec, rate, language, lengths, flat)
}

type inProcessVAD struct {
	vad        *native.VAD
	windowSize int
}

func (v *inProcessVAD) Accept(windows []float32) ([]bool, error) {
	n := len(windows) / v.windowSize
	out := make([]bool, n)
	for i := 0; i < n; i++ {
		v.vad.Accept(windows[i*v.windowSize : (i+1)*v.windowSize])
		out[i] = v.vad.Speech()
	}
	return out, nil
}

func (v *inProcessVAD) Close() {
	if v.vad != nil {
		v.vad.Destroy()
		v.vad = nil
	}
}
