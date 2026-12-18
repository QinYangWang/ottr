package translate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ottr/internal/workerstderr"
)

// defaultLlamaIdleTimeout is how long llama-server stays warm after the last
// translation request before it exits. The model is most of the memory a local
// translation costs (~1.3 GB for a 2B Q4 quant), so it is only kept while lines
// are actually being translated; a warm restart costs about half a second.
const defaultLlamaIdleTimeout = 5 * time.Second

var errLlamaClosed = errors.New("llama-server runtime is closed")

// llamaRuntime manages a single on-demand llama-server sidecar process for
// local GGUF subtitle translation. It starts lazily on the first translation
// call (or ahead of it through PrepareLocal), stays warm only while requests
// keep arriving, exposes its PID for performance monitoring, and exits a few
// seconds after the last one so the model's memory goes back to the OS.
type llamaRuntime struct {
	mu          sync.Mutex
	run         *llamaRun
	closed      bool
	idleTimeout time.Duration

	// command and wait are the process launcher and the readiness wait; tests
	// replace them so no llama-server binary is needed.
	command func(name string, args ...string) *exec.Cmd
	wait    func(healthURL string, done <-chan struct{}, stderr *workerstderr.Tail) error

	extraPIDsMu sync.Mutex
	extraPIDs   map[int]struct{}
}

// llamaRun is one llama-server process: while it is starting, ready is open
// and other callers wait on it instead of starting a second one.
type llamaRun struct {
	cmd       *exec.Cmd
	done      chan struct{} // closed when the process exited
	ready     chan struct{} // closed once the startup result (startErr) is known
	startErr  error
	pid       int
	active    int // summary/translation requests holding the model open
	modelPath string
	baseURL   string
	healthURL string
	idleTimer *time.Timer
}

func (run *llamaRun) alive() bool {
	select {
	case <-run.done:
		return false
	default:
		return true
	}
}

func newLlamaRuntime() *llamaRuntime {
	return &llamaRuntime{idleTimeout: defaultLlamaIdleTimeout}
}

func llamaThreads() int {
	return min(6, max(2, runtime.NumCPU()/2))
}

func pickLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// Ensure starts llama-server with modelPath if none is running for it, waits
// for /health to report 200 OK, resets the idle timer, and returns its
// OpenAI-compatible base URL (http://127.0.0.1:<port>/v1).
//
// Concurrent callers share one startup: a second Ensure that arrives while the
// model is still loading waits for that same process rather than launching
// another.
func (r *llamaRuntime) Ensure(ctx context.Context, binPath, modelPath string) (string, error) {
	if binPath == "" {
		return "", errors.New("llama-server is not installed; download a local translation model in Settings › Translation")
	}
	if modelPath == "" {
		return "", errors.New("no local translation model installed; download one in Settings › Translation")
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return "", errLlamaClosed
	}
	if err := ctx.Err(); err != nil {
		r.mu.Unlock()
		return "", err
	}
	if run := r.run; run != nil && run.modelPath == modelPath && run.alive() {
		r.resetIdleLocked(run)
		r.mu.Unlock()
		return r.await(ctx, run)
	}
	r.stopLocked()
	run, err := r.startLocked(binPath, modelPath)
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	r.run = run
	r.mu.Unlock()
	return r.await(ctx, run)
}

// Acquire starts or shares llama-server for modelPath and pins it while the
// returned release is not called, so an idle timeout cannot stop a long request
// (such as a local summary) before it finishes.
func (r *llamaRuntime) Acquire(ctx context.Context, binPath, modelPath string) (string, func(), error) {
	baseURL, err := r.Ensure(ctx, binPath, modelPath)
	if err != nil {
		return "", nil, err
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return "", nil, errLlamaClosed
	}
	run := r.run
	if run == nil || !run.alive() || run.modelPath != modelPath {
		r.mu.Unlock()
		return baseURL, func() {}, nil
	}
	run.active++
	r.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			r.mu.Lock()
			if run.active > 0 {
				run.active--
			}
			if run.active == 0 && r.run == run {
				r.resetIdleLocked(run)
			}
			r.mu.Unlock()
		})
	}
	return baseURL, release, nil
}

func (r *llamaRuntime) await(ctx context.Context, run *llamaRun) (string, error) {
	select {
	case <-run.ready:
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return "", errLlamaClosed
		}
		if run.startErr != nil {
			return "", run.startErr
		}
		return run.baseURL, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// startLocked launches one llama-server process and returns before it is
// ready: readyUp reports readiness through run.ready. r.mu is held.
func (r *llamaRuntime) startLocked(binPath, modelPath string) (*llamaRun, error) {
	port, err := pickLoopbackPort()
	if err != nil {
		return nil, fmt.Errorf("allocate llama-server port: %w", err)
	}
	args := []string{
		"-m", modelPath,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"-c", "16384",
		"-np", "2",
		"-t", strconv.Itoa(llamaThreads()),
		"-ngl", "auto",
		"--no-webui",
		"--cache-prompt",
	}
	command := r.command
	if command == nil {
		command = exec.Command
	}
	cmd := command(binPath, args...)
	configureLlamaCmd(cmd)
	var stderr workerstderr.Tail
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start llama-server: %w", err)
	}
	run := &llamaRun{
		cmd:       cmd,
		done:      make(chan struct{}),
		ready:     make(chan struct{}),
		modelPath: modelPath,
		baseURL:   fmt.Sprintf("http://127.0.0.1:%d/v1", port),
		healthURL: fmt.Sprintf("http://127.0.0.1:%d/health", port),
	}
	if cmd.Process != nil {
		run.pid = cmd.Process.Pid
	}
	go func() {
		_ = cmd.Wait()
		close(run.done)
		r.mu.Lock()
		if r.run == run {
			r.stopLocked()
		}
		r.mu.Unlock()
	}()
	go r.readyUp(run, &stderr)
	return run, nil
}

// readyUp waits for llama-server's health endpoint and publishes the result to
// every caller waiting on run.ready. A failed start kills the process at once;
// a ready one starts its idle countdown.
func (r *llamaRuntime) readyUp(run *llamaRun, stderr *workerstderr.Tail) {
	wait := r.wait
	var err error
	if wait != nil {
		err = wait(run.healthURL, run.done, stderr)
	} else {
		err = waitLlamaHealth(context.Background(), run.healthURL, run.done, stderr)
	}
	r.mu.Lock()
	run.startErr = err
	if r.run == run {
		if err != nil {
			r.stopLocked()
		} else {
			r.resetIdleLocked(run)
		}
	}
	r.mu.Unlock()
	close(run.ready)
}

func waitLlamaHealth(ctx context.Context, healthURL string, done <-chan struct{}, stderr *workerstderr.Tail) error {
	deadline := time.Now().Add(45 * time.Second)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			msg := strings.TrimSpace(stderr.String())
			if len(msg) > 400 {
				msg = msg[len(msg)-400:]
			}
			if msg != "" {
				return fmt.Errorf("llama-server exited during startup: %s", msg)
			}
			return errors.New("llama-server exited during startup")
		default:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
		case <-time.After(120 * time.Millisecond):
		}
	}
	return errors.New("llama-server did not become ready in time")
}

// resetIdleLocked arms run's exit for idleTimeout after the last request.
func (r *llamaRuntime) resetIdleLocked(run *llamaRun) {
	if r.idleTimeout <= 0 {
		return
	}
	if run.idleTimer != nil {
		run.idleTimer.Stop()
	}
	run.idleTimer = time.AfterFunc(r.idleTimeout, func() {
		r.mu.Lock()
		if r.run == run && run.active == 0 {
			r.stopLocked()
		}
		r.mu.Unlock()
	})
}

// stopLocked ends the current run, if any. r.mu is held.
func (r *llamaRuntime) stopLocked() {
	run := r.run
	if run == nil {
		return
	}
	r.run = nil
	if run.idleTimer != nil {
		run.idleTimer.Stop()
		run.idleTimer = nil
	}
	if run.cmd != nil && run.cmd.Process != nil {
		_ = run.cmd.Process.Kill()
	}
	<-run.done
}

// Close terminates the worker and prevents further launches.
func (r *llamaRuntime) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	r.stopLocked()
}

func (r *llamaRuntime) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

// TrackWorkerPID registers a PID (primarily for tests) until the returned
// cleanup function is invoked.
func (r *llamaRuntime) TrackWorkerPID(pid int) func() {
	if pid <= 0 {
		return func() {}
	}
	r.extraPIDsMu.Lock()
	if r.extraPIDs == nil {
		r.extraPIDs = map[int]struct{}{}
	}
	r.extraPIDs[pid] = struct{}{}
	r.extraPIDsMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.extraPIDsMu.Lock()
			delete(r.extraPIDs, pid)
			r.extraPIDsMu.Unlock()
		})
	}
}

// WorkerPIDs returns the active llama-server PID(s) for performance monitoring.
func (r *llamaRuntime) WorkerPIDs() []int {
	var out []int
	r.mu.Lock()
	if run := r.run; run != nil && run.alive() && run.pid > 0 {
		out = append(out, run.pid)
	}
	r.mu.Unlock()

	r.extraPIDsMu.Lock()
	for pid := range r.extraPIDs {
		if !slices.Contains(out, pid) {
			out = append(out, pid)
		}
	}
	r.extraPIDsMu.Unlock()
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return out
}
