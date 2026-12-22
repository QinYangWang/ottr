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
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"ottr/internal/models"
	"ottr/internal/workerstderr"
)

// CrispTTSServer owns a single, lazily started local speech server.
type CrispTTSServer struct {
	backend          string
	voiceDir, apiKey string
	resolve          func() (string, error)
	command          func(string, ...string) *exec.Cmd
	mu               sync.Mutex
	run              *crispTTSRun
	closed           bool
	requestOnce      sync.Once
	requests         chan struct{}
}

type crispTTSRun struct {
	cancel  context.CancelFunc
	ready   chan struct{}
	done    chan struct{}
	retired chan struct{}
	url     string
	err     error
	stderr  crispTTSStderr
}

type crispTTSStderr struct {
	mu   sync.Mutex
	tail []byte
}

func (s *crispTTSStderr) Write(p []byte) (int, error) {
	const limit = 4096
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(p) >= limit {
		s.tail = append(s.tail[:0], p[len(p)-limit:]...)
	} else {
		if excess := len(s.tail) + len(p) - limit; excess > 0 {
			s.tail = s.tail[:copy(s.tail, s.tail[excess:])]
		}
		s.tail = append(s.tail, p...)
	}
	return len(p), nil
}

func NewCrispTTSServer(service *Service, backend string) *CrispTTSServer {
	return &CrispTTSServer{backend: backend, resolve: service.readyCrispASR, command: exec.Command}
}

func NewCrispTTSVoiceServer(service *Service, backend, voiceDir, apiKey string) *CrispTTSServer {
	s := NewCrispTTSServer(service, backend)
	s.voiceDir, s.apiKey = voiceDir, apiKey
	return s
}

// BaseURL waits for the shared server. Canceling a request does not shut down
// the server or interrupt another request that is waiting for the model.
func (s *CrispTTSServer) BaseURL(ctx context.Context) (string, error) {
	r, err := s.readyRun(ctx)
	if err != nil {
		return "", err
	}
	return r.url, nil
}

func (s *CrispTTSServer) readyRun(ctx context.Context) (*crispTTSRun, error) {
	for {
		r, err := s.currentRun(ctx)
		if err != nil {
			return nil, err
		}
		select {
		case <-r.retired:
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-r.done:
				continue
			}
		default:
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.ready:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if r.err != nil {
				select {
				case <-r.done:
					return nil, s.withStderr(r, r.err)
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return r, nil
		}
	}
}

func (s *CrispTTSServer) currentRun(ctx context.Context) (*crispTTSRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.closed {
		return nil, errors.New("local CrispASR TTS is closed")
	}
	if s.run != nil {
		select {
		case <-s.run.done:
			s.run = nil
		default:
		}
	}
	r := s.run
	if r == nil {
		runCtx, cancel := context.WithCancel(context.Background())
		r = &crispTTSRun{cancel: cancel, ready: make(chan struct{}), done: make(chan struct{}), retired: make(chan struct{})}
		s.run = r
		go s.serve(runCtx, r)
	}
	return r, nil
}

// Synthesize serializes speech requests to this backend and retries one
// disconnected request with a fresh process.
func (s *CrispTTSServer) Synthesize(ctx context.Context, request func(string) ([]byte, error)) ([]byte, error) {
	s.requestOnce.Do(func() { s.requests = make(chan struct{}, 1) })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case s.requests <- struct{}{}:
		defer func() { <-s.requests }()
	}
	var first error
	for {
		r, err := s.readyRun(ctx)
		if err != nil {
			return nil, errors.Join(first, fmt.Errorf("start built-in TTS: %w", err))
		}
		wav, err := request(r.url)
		if err == nil {
			return wav, nil
		}
		if ctx.Err() != nil || !crispTTSDisconnected(err) {
			return nil, errors.Join(first, err)
		}
		close(r.retired)
		r.cancel()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.done:
		}
		err = s.withStderr(r, err)
		if first != nil {
			return nil, errors.Join(first, err)
		}
		first = err
	}
}

func crispTTSDisconnected(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	if runtime.GOOS == "windows" {
		const wsaConnAborted, wsaConnReset, wsaConnRefused = syscall.Errno(10053), syscall.Errno(10054), syscall.Errno(10061)
		return errors.Is(err, wsaConnAborted) || errors.Is(err, wsaConnReset) || errors.Is(err, wsaConnRefused)
	}
	return false
}

func (s *CrispTTSServer) withStderr(r *crispTTSRun, err error) error {
	r.stderr.mu.Lock()
	detail := strings.TrimSpace(string(r.stderr.tail))
	r.stderr.mu.Unlock()
	if s.apiKey != "" {
		detail = strings.ReplaceAll(detail, s.apiKey, "[redacted]")
	}
	if s.voiceDir != "" {
		detail = strings.ReplaceAll(detail, s.voiceDir, "[voice directory]")
	}
	if detail == "" {
		return err
	}
	return fmt.Errorf("%w; CrispASR stderr:\n%s", err, detail)
}

func (s *CrispTTSServer) serve(ctx context.Context, r *crispTTSRun) {
	defer close(r.done)
	defer r.cancel()
	cmd, origin, err := s.start(ctx, &r.stderr)
	if err != nil {
		r.err = err
		close(r.ready)
		return
	}
	wait := make(chan error, 1)
	go func() {
		wait <- cmd.Wait()
		close(wait)
	}()
	if err := waitForCrispTTS(ctx, origin, s.backend, wait); err != nil {
		r.err = err
		close(r.ready)
		stopCrispTTS(cmd, wait)
		return
	}
	r.url = origin + "/v1"
	close(r.ready)
	select {
	case <-wait:
	case <-ctx.Done():
		stopCrispTTS(cmd, wait)
	}
}

func (s *CrispTTSServer) start(ctx context.Context, stderr io.Writer) (*exec.Cmd, string, error) {
	bin, err := s.resolve()
	if err != nil {
		return nil, "", fmt.Errorf("local CrispASR TTS: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("local CrispASR TTS: reserve port: %w", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	if err := ln.Close(); err != nil {
		return nil, "", err
	}
	args := crispTTSArgs(s.backend, addr.Port)
	if s.voiceDir != "" {
		args = append(args, "--voice-dir", s.voiceDir)
	}
	cmd := s.command(bin, args...)
	cmd.Env = append(cmd.Environ(), "CRISPASR_API_KEYS="+s.apiKey)
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	configureWorkerCmd(cmd)
	if err := cmd.Start(); err != nil {
		return nil, "", fmt.Errorf("local CrispASR TTS: start: %w", err)
	}
	return cmd, "http://" + addr.String(), nil
}

func crispTTSArgs(backend string, port int) []string {
	args := []string{"--server", "--backend", backend, "-m", "auto",
		"--host", "127.0.0.1", "--port", strconv.Itoa(port), "-t", "2", "--no-punctuation"}
	switch backend {
	case "piper":
		args = append(args, "-l", "en")
	case "irodori-tts":
		args = append(args, "-l", "ja", "--tts-steps", "8")
	}
	return args
}

func waitForCrispTTS(ctx context.Context, origin, backend string, wait <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("local CrispASR TTS: waiting for model: %w", ctx.Err())
		case err := <-wait:
			return crispTTSExitError(err)
		case <-ticker.C:
			if crispTTSHealthy(ctx, origin, backend) {
				select {
				case err := <-wait:
					return crispTTSExitError(err)
				default:
					return ctx.Err()
				}
			}
		}
	}
}

func crispTTSExitError(err error) error {
	if err != nil {
		return fmt.Errorf("local CrispASR TTS: exited before readiness: %w", err)
	}
	return errors.New("local CrispASR TTS: exited before readiness")
}

func crispTTSHealthy(ctx context.Context, origin, backend string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/health", nil)
	if err != nil {
		return false
	}
	req.Close = true
	client := http.Client{Timeout: 250 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var health struct{ Status, Backend string }
	return resp.StatusCode == http.StatusOK &&
		json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&health) == nil &&
		health.Status == "ok" && health.Backend == backend
}

func stopCrispTTS(cmd *exec.Cmd, wait <-chan error) {
	if cmd.Process.Signal(os.Interrupt) == nil {
		select {
		case <-wait:
			return
		case <-time.After(time.Second):
		}
	}
	_ = cmd.Process.Kill()
	<-wait
}

// Close stops and reaps the owned process and prevents any subsequent start.
func (s *CrispTTSServer) Close() error {
	s.mu.Lock()
	s.closed = true
	r := s.run
	s.mu.Unlock()
	if r != nil {
		r.cancel()
		<-r.done
	}
	return nil
}

// asrThreads picks the thread count for offline CrispASR jobs. Since no
// concurrent diarization worker competes for CPU, offline can use up to 8
// cores while leaving headroom for the desktop UI.
func asrThreads() int { return asrThreadsFor(runtime.NumCPU()) }

func asrThreadsFor(cpus int) int {
	return min(8, max(2, cpus-1))
}

// Reserve CPU for capture, translation and the desktop. Thread count and
// cadence are fixed for a process, so overrides take effect on the next start.
func liveThreadsFor(cpus int) int {
	return min(4, max(1, cpus/2))
}

func liveInt(key string, fallback, low, high int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil || n < low || n > high {
		return fallback
	}
	return n
}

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
// Stricter VAD (0.68, min 400 ms), non-speech token suppression (-sns), and
// conservative decoder thresholds suppress hallucinated speech on background music.
func crispASRBaseArgs(mdl models.ASRModel, lang string, threads int, vadPath string) []string {
	return crispASRBaseArgsWithTuning(mdl, lang, threads, vadPath, DefaultTuning())
}

func crispASRBaseArgsWithTuning(mdl models.ASRModel, lang string, threads int, vadPath string, tuning Tuning) []string {
	tuning = tuning.Normalized()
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
	if tuning.SuppressNST {
		args = append(args, "-sns")
	}
	args = append(args, "--sensitivity", tuning.Sensitivity)
	if vadPath != "" {
		vadThold := strings.TrimSpace(os.Getenv("OTTR_VAD_THRESHOLD"))
		if vadThold == "" {
			vadThold = strconv.FormatFloat(tuning.VADThreshold, 'f', 2, 64)
		}
		args = append(args,
			"--vad", "--vad-model", vadPath,
			"--vad-threshold", vadThold,
			"--vad-min-speech-duration-ms", strconv.Itoa(tuning.VADMinSpeechMs),
		)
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
func transcribeCrispASR(ctx context.Context, binPath, vadPath string, mdl models.ASRModel, lang, mediaPath string, tuning Tuning, progress func(float64), onPID func(int) func()) ([]Segment, error) {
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

	tuning = tuning.Normalized()
	outBase := filepath.Join(tmpDir, "out")
	args := crispASRBaseArgsWithTuning(mdl, lang, asrThreads(), vadPath, tuning)
	args = append(args, "-np", "-sp", "-ojf", "-of", outBase, "-f", wavPath)

	cmd := exec.CommandContext(ctx, binPath, args...)
	var stderr workerstderr.Tail
	cmd.Stderr = &stderr
	cmd.WaitDelay = 2 * time.Second
	configureWorkerCmd(cmd)
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("crispasr: %w", err)
	}
	if onPID != nil && cmd.Process != nil {
		defer onPID(cmd.Process.Pid)()
	}
	if err := cmd.Wait(); err != nil {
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
	segs, err := parseCrispASRJSONWithFilter(data, tuning.FilterHallucinated)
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
	return parseCrispASRJSONWithFilter(data, true)
}

func parseCrispASRJSONWithFilter(data []byte, filterHallucinated bool) ([]Segment, error) {
	var parsed crispasrCLIOutput
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("crispasr decode json: %w", err)
	}
	labels := map[string]int{}
	out := make([]Segment, 0, len(parsed.Transcription))
	for _, s := range parsed.Transcription {
		text := strings.TrimSpace(s.Text)
		if text == "" || (filterHallucinated && isHallucinatedSpeech(text)) {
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
	return parseCrispASRStreamEventWithFilter(line, true)
}

func parseCrispASRStreamEventWithFilter(line []byte, filterHallucinated bool) (LiveSubtitle, bool) {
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
		if text == "" || (filterHallucinated && isHallucinatedSpeech(text)) {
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
		if text == "" || (filterHallucinated && isHallucinatedSpeech(text)) {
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

var knownBGMHallucinations = map[string]bool{
	"ご視聴ありがとうございました":       true,
	"ご視聴ありがとうございます":        true,
	"最後までご視聴ありがとうございました":   true,
	"チャンネル登録よろしくお願いします":    true,
	"チャンネル登録お願いします":        true,
	"チャンネル登録高評価よろしくお願いします": true,
	"字幕":   true,
	"字幕提供": true,
	"请不吝点赞订阅转发打赏支持明镜与点点栏目": true,
	"感谢观看":                true,
	"谢谢观看":                true,
	"谢谢大家观看":              true,
	"字幕组":                 true,
	"优优独播剧场":              true,
	"字幕由":                 true,
	"thankyouforwatching": true,
	"thanksforwatching":   true,
	"pleasesubscribe":     true,
	"subtitlesby":         true,
	"captionsby":          true,
	"amaraorg":            true,
	"mbcnews":             true,
}

// isHallucinatedSpeech detects music markers, bracketed sound tags, degenerate
// repetition loops, and known BGM/silence caption artifacts emitted when an
// ASR model decodes background music.
func isHallucinatedSpeech(text string) bool {
	s := strings.TrimSpace(text)
	if s == "" {
		return true
	}
	// Pure music-note wrapped lines (e.g. "♪ ...", "♫ la la ♫").
	if strings.ContainsAny(s, "♪♫♬🎵🎶") {
		cleaned := strings.TrimSpace(strings.Trim(s, "♪♫♬🎵🎶 \t"))
		if cleaned == "" || strings.HasPrefix(s, "♪") || strings.HasPrefix(s, "♫") || strings.HasSuffix(s, "♪") || strings.HasSuffix(s, "♫") {
			return true
		}
	}
	// Entire utterance is a bracketed non-speech annotation: [Music], [音楽], (BGM), 【拍手】.
	for _, pair := range [][2]string{{"[", "]"}, {"(", ")"}, {"（", "）"}, {"【", "】"}, {"*", "*"}} {
		if strings.HasPrefix(s, pair[0]) && strings.HasSuffix(s, pair[1]) && len(s) > len(pair[0])+len(pair[1]) {
			inner := s[len(pair[0]) : len(s)-len(pair[1])]
			if !strings.Contains(inner, pair[1]) {
				return true
			}
		}
	}

	// Normalize to alphanumeric/CJK runes only.
	var coreBuilder strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		coreBuilder.WriteRune(unicode.ToLower(r))
	}
	core := coreBuilder.String()
	if core == "" {
		return true
	}
	if knownBGMHallucinations[core] {
		return true
	}
	if hasDegenerateRepetition(core) {
		return true
	}
	return false
}

// hasDegenerateRepetition reports whether core consists of a single rune
// repeated 5+ times consecutively or a short unit (1..6 runes) repeated 3+
// times covering the whole string (classic BGM hallucination loop).
func hasDegenerateRepetition(core string) bool {
	runes := []rune(core)
	n := len(runes)
	if n < 4 {
		return false
	}
	run := 1
	for i := 1; i < n; i++ {
		if runes[i] == runes[i-1] {
			run++
			if run >= 5 {
				return true
			}
		} else {
			run = 1
		}
	}
	// A repeated unit of one or two runes is ordinary speech in Japanese
	// (はいはいはい, そうそうそう), so it only counts as a loop once it has run
	// past anything a speaker says.
	for unit := 1; unit <= 6 && unit*3 <= n; unit++ {
		if n%unit != 0 {
			continue
		}
		minRepeats := 3
		if unit <= 2 {
			minRepeats = 4
		}
		repeats := n / unit
		if repeats < minRepeats {
			continue
		}
		allMatch := true
		for i := unit; i < n; i++ {
			if runes[i] != runes[i%unit] {
				allMatch = false
				break
			}
		}
		if allMatch {
			return true
		}
	}
	return false
}

// liveStreamStepMs is how often `crispasr --stream` re-runs VAD over the open
// utterance, and so how often a partial line is revised. 500 ms cut lines in
// the wrong places (17.6% character error on a 24-minute Japanese video against
// a full-file transcript); 800 ms matches 1000 ms on average across four
// 3-minute samples (17.9%) while revising partials a quarter more often, which
// keeps the caption moving instead of stalling and then jumping a whole clause.
const liveStreamStepMs = 800

// liveStreamMergeGap caps how much silence is bridged inside one utterance. It
// has to stay below the final-on-silence window, or a line is closed before it
// can be merged with the words that follow it.
func liveStreamMergeGap(silenceFinalMs int) int {
	return min(400, max(100, silenceFinalMs/2))
}

// crispASRStreamArgsWithTuning builds the full `crispasr --stream` command
// line: the shared CLI flags plus the live segmentation window that decides
// where one subtitle line ends and the next begins.
func crispASRStreamArgsWithTuning(mdl models.ASRModel, lang, vadPath string, tuning Tuning) []string {
	tuning = tuning.Normalized()
	threads := liveInt("OTTR_LIVE_THREADS", liveThreadsFor(runtime.NumCPU()), 1, 16)
	step := liveStreamStepMs
	if mdl.Kind == models.KindCohereTranscribe2Nano {
		step = 1200
	}
	step = liveInt("OTTR_LIVE_STEP_MS", step, 500, 3000)
	args := append([]string{"--stream", "--stream-json"}, crispASRBaseArgsWithTuning(mdl, lang, threads, vadPath, tuning)...)
	args = append(args,
		"--stream-step", strconv.Itoa(step),
		"--stream-final-on-silence-ms", strconv.Itoa(tuning.SilenceFinalMs),
		"--stream-vad-merge-gap-ms", strconv.Itoa(liveStreamMergeGap(tuning.SilenceFinalMs)),
		"--stream-utterance-max-sec", strconv.Itoa(tuning.MaxUtteranceSec),
	)
	if vadPath != "" {
		args = append(args, "--vad-max-speech-duration-s", strconv.Itoa(tuning.MaxUtteranceSec))
	}
	if mdl.Backend == "cohere_v2" {
		mode := "clean"
		if tuning.Verbatim {
			mode = "verbatim"
		}
		args = append(args, "--transcript-mode", mode)
	}
	return args
}

// startCrispASRStream spawns one dedicated `crispasr --stream --stream-json`
// subprocess for a live recording session. When vadPath (firered-vad.gguf) is
// present, --vad --vad-model enables accurate silence finalization at
// --stream-final-on-silence-ms and skips silent windows. Closing the
// sink flushes stdin and terminates the subprocess immediately so 100% of
// memory is returned to the OS.
func startCrispASRStream(binPath, vadPath string, mdl models.ASRModel, lang string, rate, channels int, tuning Tuning, emit func(LiveSubtitle), onPID func(int) func()) (io.WriteCloser, error) {
	if binPath == "" {
		return nil, errors.New("crispasr: binary path is empty")
	}
	if mdl.GGUF == "" {
		return nil, fmt.Errorf("crispasr: model %s has no GGUF file", mdl.Dir)
	}
	tuning = tuning.Normalized()
	args := crispASRStreamArgsWithTuning(mdl, lang, vadPath, tuning)
	return startCrispASRStreamCommand(exec.Command(binPath, args...), rate, channels, tuning, emit, onPID)
}

func startCrispASRStreamCommand(cmd *exec.Cmd, rate, channels int, tuning Tuning, emit func(LiveSubtitle), onPID func(int) func()) (*crispasrLiveSink, error) {
	configureWorkerCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("crispasr stream stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("crispasr stream stdout: %w", err)
	}
	stderr := &workerstderr.Tail{}
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("crispasr stream start: %w", err)
	}
	var untrack func()
	if onPID != nil && cmd.Process != nil {
		untrack = onPID(cmd.Process.Pid)
	}

	sink := &crispasrLiveSink{
		cmd:                cmd,
		stdin:              stdin,
		conv:               NewConverter(rate, channels),
		emit:               emit,
		filterHallucinated: tuning.FilterHallucinated,
		queue:              make(chan []byte, 2048),
		done:               make(chan struct{}),
		readEnd:            make(chan struct{}),
		stderr:             stderr,
	}
	go sink.writeLoop()
	go sink.readLoop(stdout)
	go func() {
		defer func() {
			if untrack != nil {
				untrack()
			}
			close(sink.done)
		}()
		<-sink.readEnd
		_ = cmd.Wait()
	}()
	return sink, nil
}

type crispasrLiveSink struct {
	cmd                *exec.Cmd
	stdin              io.WriteCloser
	conv               *Converter
	emit               func(LiveSubtitle)
	filterHallucinated bool
	queue              chan []byte
	done               chan struct{}
	readEnd            chan struct{}
	stderr             *workerstderr.Tail

	writeMu sync.Mutex
	mu      sync.Mutex
	queued  int64
	dropped int64
	warned  bool
	behind  bool
	peak    int64
	closed  bool
}

func (s *crispasrLiveSink) Write(pcm []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closed {
		return 0, io.ErrClosedPipe
	}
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
	size := int64(len(b))
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	fits := s.queued+size <= liveQueueAudio*32
	if fits {
		s.queued += size
		s.peak = max(s.peak, s.queued)
	}
	s.mu.Unlock()
	if fits {
		select {
		case s.queue <- b:
			s.checkBacklog()
			return
		default:
		}
		s.mu.Lock()
		s.queued -= size
		s.mu.Unlock()
	}
	s.recordDrop(size)
}

// CaptureDropped reports losses before resampling in the same time units.
func (s *crispasrLiveSink) CaptureDropped(ms int64) {
	s.recordDrop(ms * 32)
}

func (s *crispasrLiveSink) checkBacklog() {
	s.mu.Lock()
	ms := s.queued / 32
	warn := ms >= 2000 && !s.behind
	if warn {
		s.behind = true
	}
	s.mu.Unlock()
	if warn && s.emit != nil {
		s.emit(LiveSubtitle{Warn: fmt.Sprintf("Live ASR backlog: %d ms", ms)})
	}
}

func (s *crispasrLiveSink) recordDrop(size int64) {
	s.mu.Lock()
	s.dropped += size
	warn := !s.warned && s.dropped >= liveWarnAudio*32
	if warn {
		s.warned = true
	}
	dropped, peak := s.dropped/32, s.peak/32
	s.mu.Unlock()
	if warn && s.emit != nil {
		s.emit(LiveSubtitle{Warn: fmt.Sprintf("Live ASR dropped %d ms of audio (peak queue %d ms)", dropped, peak)})
	}
}

func (s *crispasrLiveSink) writeLoop() {
	defer s.stdin.Close()
	for {
		var b []byte
		select {
		case <-s.done:
			return
		case packet, ok := <-s.queue:
			if !ok {
				return
			}
			b = packet
		}
		s.mu.Lock()
		s.queued -= int64(len(b))
		if s.queued < 500*32 {
			s.behind = false
		}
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
		if sub, ok := parseCrispASRStreamEventWithFilter(sc.Bytes(), s.filterHallucinated); ok && s.emit != nil {
			s.emit(sub)
		}
	}
	// Scanner may stop on an oversized line before the child closes stdout.
	if sc.Err() != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
}

func (s *crispasrLiveSink) Close() error {
	s.writeMu.Lock()
	if s.closed {
		s.writeMu.Unlock()
		<-s.done
		return nil
	}
	if flush := s.conv.Flush(); len(flush) > 0 {
		s.push(encodePCM16LE(flush))
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	close(s.queue)
	s.writeMu.Unlock()

	// Give crispasr a brief moment after stdin EOF to emit its final utterance,
	// then terminate immediately so memory returns to the OS without delay.
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
	}
	<-s.done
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
