package asr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ottr/internal/models"
)

// asrThreads picks the thread count for offline CrispASR jobs. Since no
// concurrent diarization worker competes for CPU, offline can use up to 8
// cores while leaving headroom for the desktop UI.
func asrThreads() int { return asrThreadsFor(runtime.NumCPU()) }

func asrThreadsFor(cpus int) int {
	return min(8, max(2, cpus-1))
}

// liveThreads picks the thread count for 1x real-time live subtitles.
func liveThreads() int { return 2 }

// probeCrispASRVersion runs `crispasr --version` and parses its version line.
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

// crispASRBaseArgs builds the common CLI flags for both offline and streaming
// CrispASR invocations. CPU mode (-ng) is the default for ~60 ms cold start
// and minimal RSS (~236 MB Q4_K); OTTR_CRISPASR_GPU=1 opts into GPU acceleration.
func crispASRBaseArgs(mdl models.ASRModel, lang string, threads int, vadPath string) []string {
	if threads <= 0 {
		threads = asrThreads()
	}
	args := []string{
		"-m", mdl.GGUF,
		"-t", strconv.Itoa(threads),
	}
	if mdl.Backend != "" {
		args = append(args, "--backend", mdl.Backend)
	}
	if norm := crispASRLanguage(mdl.Kind, lang); norm != "" {
		args = append(args, "-l", norm)
	}
	if vadPath != "" {
		args = append(args, "--vad", "--vad-model", vadPath)
	}
	if os.Getenv("OTTR_CRISPASR_GPU") != "1" {
		args = append(args, "-ng")
	}
	return args
}

// transcribeCrispASR runs a single-task CrispASR CLI subprocess for mediaPath
// and lets the process exit immediately when done (or on ctx cancellation) so
// 100% of ggml memory is reclaimed by the OS with zero idle residency.
// When vadPath (firered-vad.gguf) is available, --vad skips silent sections and
// segments long audio into speech chunks for significantly faster offline runs.
func transcribeCrispASR(ctx context.Context, binPath, vadPath string, mdl models.ASRModel, lang, mediaPath string, progress func(float64)) ([]Segment, error) {
	if binPath == "" {
		return nil, errors.New("crispasr: binary path is empty")
	}
	if mdl.GGUF == "" {
		return nil, fmt.Errorf("crispasr: model %s has no GGUF file", mdl.Dir)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "ottr-crispasr-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	wavPath := filepath.Join(tmpDir, "input.wav")
	if err := ExtractWav(ctx, mediaPath, wavPath); err != nil {
		return nil, fmt.Errorf("crispasr extract audio: %w", err)
	}
	if progress != nil {
		progress(0.15)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	outBase := filepath.Join(tmpDir, "out")
	args := crispASRBaseArgs(mdl, lang, asrThreads(), vadPath)
	args = append(args, "-np", "-sp", "-ojf", "-of", outBase, "-f", wavPath)

	cmd := exec.CommandContext(ctx, binPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	configureWorkerCmd(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if msg != "" {
			return nil, fmt.Errorf("crispasr: %w (%s)", err, msg)
		}
		return nil, fmt.Errorf("crispasr: %w", err)
	}

	data, err := os.ReadFile(outBase + ".json")
	if err != nil {
		return nil, fmt.Errorf("crispasr read output json: %w", err)
	}
	segs, err := parseCrispASRJSON(data)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress(1)
	}
	return segs, nil
}

type crispasrCLIOutput struct {
	Transcription []crispasrCLISegment `json:"transcription"`
}

type crispasrCLISegment struct {
	Offsets struct {
		From int64 `json:"from"`
		To   int64 `json:"to"`
	} `json:"offsets"`
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
}

func parseCrispASRJSON(data []byte) ([]Segment, error) {
	var parsed crispasrCLIOutput
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("crispasr decode json: %w", err)
	}
	labels := map[string]int{}
	out := make([]Segment, 0, len(parsed.Transcription))
	for _, s := range parsed.Transcription {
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
			StartMs: s.Offsets.From,
			EndMs:   s.Offsets.To,
			Text:    text,
			Speaker: spk,
		})
	}
	return out, nil
}

// crispasrStreamEvent matches one JSON-Lines event emitted by
// `crispasr --stream --stream-json` (docs/streaming.md).
type crispasrStreamEvent struct {
	Type        string  `json:"type"`
	UtteranceID int64   `json:"utterance_id"`
	Text        string  `json:"text"`
	Speaker     string  `json:"speaker"`
	T0          float64 `json:"t0"`
	T1          float64 `json:"t1"`
	T           float64 `json:"t"`
}

// parseCrispASRStreamEvent converts one `--stream-json` stdout line into a
// LiveSubtitle. Returns ok=false for non-subtitle events (such as "silence"
// heartbeats or empty text).
func parseCrispASRStreamEvent(line []byte) (LiveSubtitle, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return LiveSubtitle{}, false
	}
	var ev crispasrStreamEvent
	if err := json.Unmarshal(line, &ev); err != nil {
		return LiveSubtitle{}, false
	}
	switch ev.Type {
	case "partial":
		text := strings.TrimSpace(ev.Text)
		if text == "" {
			return LiveSubtitle{}, false
		}
		return LiveSubtitle{
			Utterance: ev.UtteranceID,
			StartMs:   int64(math.Round(ev.T0 * 1000)),
			EndMs:     int64(math.Round(ev.T1 * 1000)),
			Text:      text,
			Final:     false,
		}, true
	case "final":
		text := strings.TrimSpace(ev.Text)
		if text == "" {
			return LiveSubtitle{}, false
		}
		return LiveSubtitle{
			Utterance: ev.UtteranceID,
			StartMs:   int64(math.Round(ev.T0 * 1000)),
			EndMs:     int64(math.Round(ev.T1 * 1000)),
			Text:      text,
			Final:     true,
		}, true
	default:
		return LiveSubtitle{}, false
	}
}

// startCrispASRStream spawns one dedicated `crispasr --stream --stream-json`
// subprocess for a live recording session. When vadPath (firered-vad.gguf) is
// present, --vad --vad-model enables accurate silence finalization at
// --stream-final-on-silence-ms (800 ms) and skips silent windows. Closing the
// sink flushes stdin and terminates the subprocess immediately so 100% of
// memory is returned to the OS.
func startCrispASRStream(binPath, vadPath string, mdl models.ASRModel, lang string, rate, channels int, emit func(LiveSubtitle)) (io.WriteCloser, error) {
	if binPath == "" {
		return nil, errors.New("crispasr: binary path is empty")
	}
	if mdl.GGUF == "" {
		return nil, fmt.Errorf("crispasr: model %s has no GGUF file", mdl.Dir)
	}
	args := append([]string{"--stream", "--stream-json"}, crispASRBaseArgs(mdl, lang, liveThreads(), vadPath)...)
	args = append(args,
		"--stream-step", "500",
		"--stream-final-on-silence-ms", "800",
	)

	cmd := exec.Command(binPath, args...)
	configureWorkerCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("crispasr stream stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("crispasr stream stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("crispasr stream start: %w", err)
	}

	sink := &crispasrLiveSink{
		cmd:     cmd,
		stdin:   stdin,
		conv:    NewConverter(rate, channels),
		emit:    emit,
		queue:   make(chan []byte, 64),
		done:    make(chan struct{}),
		readEnd: make(chan struct{}),
		stderr:  &stderr,
	}
	go sink.writeLoop()
	go sink.readLoop(stdout)
	go func() {
		_ = cmd.Wait()
		close(sink.done)
	}()
	return sink, nil
}

type crispasrLiveSink struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	conv    *Converter
	emit    func(LiveSubtitle)
	queue   chan []byte
	done    chan struct{}
	readEnd chan struct{}
	stderr  *bytes.Buffer

	mu      sync.Mutex
	queued  int64
	dropped int64
	warned  bool
	closed  bool
}

func (s *crispasrLiveSink) Write(pcm []byte) (int, error) {
	samples := s.conv.Feed(f32le(pcm))
	if len(samples) > 0 {
		s.push(encodePCM16LE(samples))
	}
	return len(pcm), nil
}

func (s *crispasrLiveSink) push(b []byte) {
	if len(b) == 0 {
		return
	}
	// 16 kHz mono s16le = 32 bytes per millisecond.
	ms := int64(len(b)) / 32
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	fits := s.queued+ms <= liveQueueAudio
	if fits {
		s.queued += ms
	}
	s.mu.Unlock()
	if fits {
		select {
		case s.queue <- b:
			return
		default:
		}
		s.mu.Lock()
		s.queued -= ms
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.dropped += ms
	warn := !s.warned && s.dropped >= liveWarnAudio
	if warn {
		s.warned = true
	}
	s.mu.Unlock()
	if warn && s.emit != nil {
		s.emit(LiveSubtitle{Warn: "Live text is behind the recording; it catches up when the audio pauses"})
	}
}

func (s *crispasrLiveSink) writeLoop() {
	defer s.stdin.Close()
	for b := range s.queue {
		s.mu.Lock()
		s.queued -= int64(len(b)) / 32
		s.mu.Unlock()
		if _, err := s.stdin.Write(b); err != nil {
			return
		}
	}
}

func (s *crispasrLiveSink) readLoop(stdout io.Reader) {
	defer close(s.readEnd)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		if sub, ok := parseCrispASRStreamEvent(sc.Bytes()); ok && s.emit != nil {
			s.emit(sub)
		}
	}
}

func (s *crispasrLiveSink) Close() error {
	if flush := s.conv.Flush(); len(flush) > 0 {
		s.push(encodePCM16LE(flush))
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		<-s.done
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	close(s.queue)

	// Give crispasr a brief moment after stdin EOF to emit its final utterance,
	// then terminate immediately so memory returns to the OS without delay.
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
		}
	}
	<-s.readEnd
	return nil
}

// encodePCM16LE converts normalized float32 samples [-1, 1] into signed 16-bit
// little-endian mono PCM bytes for `crispasr --stream` stdin.
func encodePCM16LE(samples []float32) []byte {
	out := make([]byte, len(samples)*2)
	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		v := int16(math.Round(float64(s) * 32767))
		binary.LittleEndian.PutUint16(out[i*2:], uint16(v))
	}
	return out
}
