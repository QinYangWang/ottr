package asr

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"ottr/internal/models"
)

// crispasrClient owns one isolated `crispasr --server` HTTP sidecar subprocess.
// It requires no cgo: audio pieces are encoded as in-memory 16-bit PCM WAV and
// sent to POST /inference over loopback HTTP. Closing it terminates the child
// process so the OS reclaims 100% of ggml memory immediately.
type crispasrClient struct {
	mu      sync.Mutex
	baseURL string
	http    *http.Client
	cmd     *exec.Cmd
	done    chan struct{}
	closed  bool
	backend string
	model   string
	threads int
}

// newCrispASRClientForURL constructs a client pointing at an existing HTTP
// endpoint (used by tests with httptest.Server).
func newCrispASRClientForURL(baseURL string) *crispasrClient {
	return &crispasrClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 5 * time.Minute},
		done:    make(chan struct{}),
	}
}

func startCrispASR(binPath string, mdl models.ASRModel, threads int) (*crispasrClient, error) {
	if binPath == "" {
		return nil, errors.New("crispasr: binary path is empty")
	}
	if mdl.GGUF == "" {
		return nil, fmt.Errorf("crispasr: model %s has no GGUF file", mdl.Dir)
	}
	port, err := freeLoopbackPort()
	if err != nil {
		return nil, fmt.Errorf("crispasr: allocate port: %w", err)
	}
	if threads <= 0 {
		threads = asrThreads()
	}

	args := []string{
		"--server",
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"-m", mdl.GGUF,
		"-t", strconv.Itoa(threads),
	}
	if mdl.Backend != "" {
		args = append(args, "--backend", mdl.Backend)
	}
	// Default to CPU inference (-ng) for ~60 ms startup and minimal RSS;
	// OTTR_CRISPASR_GPU=1 opts into Metal/Vulkan/CUDA acceleration.
	if os.Getenv("OTTR_CRISPASR_GPU") != "1" {
		args = append(args, "-ng")
	}

	cmd := exec.Command(binPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	configureWorkerCmd(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("crispasr: start %s: %w", binPath, err)
	}

	c := &crispasrClient{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		http:    &http.Client{Timeout: 5 * time.Minute},
		cmd:     cmd,
		done:    make(chan struct{}),
		backend: mdl.Backend,
		model:   mdl.GGUF,
		threads: threads,
	}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()

	if err := c.waitReady(30 * time.Second); err != nil {
		c.close()
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			if len(msg) > 400 {
				msg = msg[len(msg)-400:]
			}
			return nil, fmt.Errorf("crispasr: %w (%s)", err, msg)
		}
		return nil, fmt.Errorf("crispasr: %w", err)
	}
	return c, nil
}

func probeCrispASRVersion(binPath string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "--version")
	configureWorkerCmd(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("crispasr --version: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "version") {
			if _, val, ok := strings.Cut(line, ":"); ok {
				if v := strings.TrimSpace(val); v != "" {
					return v, nil
				}
			}
		}
	}
	return "unknown", nil
}

func freeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func (c *crispasrClient) waitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	probe := &http.Client{Timeout: 500 * time.Millisecond}
	for time.Now().Before(deadline) {
		select {
		case <-c.done:
			return errors.New("server exited before becoming ready")
		default:
		}
		resp, err := probe.Get(c.baseURL + "/health")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("server did not become ready within %s", timeout)
}

func (c *crispasrClient) alive() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *crispasrClient) pid() int {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

func (c *crispasrClient) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	cmd := c.cmd
	c.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
	}
}

// loadModel hot-swaps the loaded GGUF weights via POST /load.
func (c *crispasrClient) loadModel(mdl models.ASRModel) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("crispasr: closed")
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("model", mdl.GGUF); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/load", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("crispasr load: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("crispasr load: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	c.model = mdl.GGUF
	c.backend = mdl.Backend
	return nil
}

type crispasrInferenceResp struct {
	Text     string            `json:"text"`
	Backend  string            `json:"backend"`
	Duration float64           `json:"duration"`
	Segments []crispasrSegment `json:"segments"`
	Error    string            `json:"error"`
}

type crispasrSegment struct {
	T0      int64           `json:"t0"`
	T1      int64           `json:"t1"`
	Text    string          `json:"text"`
	Speaker string          `json:"speaker"`
	Tokens  []crispasrToken `json:"tokens"`
}

type crispasrToken struct {
	Text string  `json:"text"`
	T0   int64   `json:"t0"`
	T1   int64   `json:"t1"`
	P    float64 `json:"p"`
}

// DecodeBatch implements recognizer by sending each audio piece to POST /inference.
func (c *crispasrClient) DecodeBatch(rate int, language string, pieces [][]float32) ([]decodeResult, error) {
	if len(pieces) == 0 {
		return nil, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("crispasr: closed")
	}
	results := make([]decodeResult, len(pieces))
	for i, piece := range pieces {
		if len(piece) == 0 {
			continue
		}
		res, err := c.inferLocked(context.Background(), rate, language, piece, nil)
		if err != nil {
			return nil, err
		}
		results[i] = crispasrToDecodeResult(res)
	}
	return results, nil
}

// InferWithDiarization transcribes samples and requests CrispASR's built-in
// single-recording speaker diarization (e.g. method="foxnose" or "pyannote").
func (c *crispasrClient) InferWithDiarization(ctx context.Context, rate int, language string, samples []float32, method string) ([]Segment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("crispasr: closed")
	}
	if method == "" {
		method = "foxnose"
	}
	res, err := c.inferLocked(ctx, rate, language, samples, map[string]string{
		"diarize":        "true",
		"diarize_method": method,
	})
	if err != nil {
		return nil, err
	}
	return crispasrSegmentsToOttr(res.Segments), nil
}

func (c *crispasrClient) inferLocked(ctx context.Context, rate int, language string, samples []float32, extra map[string]string) (crispasrInferenceResp, error) {
	wav := encodePCM16WAV(rate, samples)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return crispasrInferenceResp{}, err
	}
	if _, err := fw.Write(wav); err != nil {
		return crispasrInferenceResp{}, err
	}
	if lang := NormalizeLanguage(language); lang != "" {
		if err := mw.WriteField("language", lang); err != nil {
			return crispasrInferenceResp{}, err
		}
	}
	for k, v := range extra {
		if err := mw.WriteField(k, v); err != nil {
			return crispasrInferenceResp{}, err
		}
	}
	if err := mw.Close(); err != nil {
		return crispasrInferenceResp{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/inference", &body)
	if err != nil {
		return crispasrInferenceResp{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return crispasrInferenceResp{}, fmt.Errorf("crispasr inference: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return crispasrInferenceResp{}, fmt.Errorf("crispasr read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return crispasrInferenceResp{}, fmt.Errorf("crispasr inference: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	var parsed crispasrInferenceResp
	if err := json.Unmarshal(data, &parsed); err != nil {
		return crispasrInferenceResp{}, fmt.Errorf("crispasr decode json: %w", err)
	}
	if parsed.Error != "" {
		return crispasrInferenceResp{}, fmt.Errorf("crispasr: %s", parsed.Error)
	}
	return parsed, nil
}

func crispasrToDecodeResult(res crispasrInferenceResp) decodeResult {
	var tokens []string
	var stamps []float64
	for _, seg := range res.Segments {
		for _, tok := range seg.Tokens {
			if tok.Text == "" {
				continue
			}
			tokens = append(tokens, tok.Text)
			stamps = append(stamps, float64(tok.T0)/1000.0)
		}
	}
	text := strings.TrimSpace(res.Text)
	if text == "" && len(res.Segments) > 0 {
		var b strings.Builder
		for _, seg := range res.Segments {
			b.WriteString(seg.Text)
		}
		text = strings.TrimSpace(b.String())
	}
	return decodeResult{
		Text:   text,
		Tokens: tokens,
		Stamps: stamps,
	}
}

func crispasrSegmentsToOttr(in []crispasrSegment) []Segment {
	labels := map[string]int{}
	out := make([]Segment, 0, len(in))
	for _, s := range in {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		spk := 0
		if raw := strings.TrimSpace(s.Speaker); raw != "" {
			if id, ok := labels[raw]; ok {
				spk = id
			} else {
				spk = len(labels) + 1
				labels[raw] = spk
			}
		}
		out = append(out, Segment{
			Idx:     len(out) + 1,
			StartMs: s.T0,
			EndMs:   s.T1,
			Text:    text,
			Speaker: spk,
		})
	}
	return out
}

// encodePCM16WAV encodes mono float32 samples at rate Hz into a standard
// 44-byte RIFF/WAVE 16-bit PCM byte slice in memory.
func encodePCM16WAV(rate int, samples []float32) []byte {
	if rate <= 0 {
		rate = 16000
	}
	dataLen := len(samples) * 2
	out := make([]byte, 44+dataLen)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataLen))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16) // PCM chunk size
	binary.LittleEndian.PutUint16(out[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(out[22:24], 1)  // mono
	binary.LittleEndian.PutUint32(out[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(rate*2)) // byte rate
	binary.LittleEndian.PutUint16(out[32:34], 2)              // block align
	binary.LittleEndian.PutUint16(out[34:36], 16)             // bits per sample
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataLen))

	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		v := int16(math.Round(float64(s) * 32767))
		binary.LittleEndian.PutUint16(out[44+i*2:], uint16(v))
	}
	return out
}
