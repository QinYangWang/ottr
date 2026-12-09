package translate

import (
	"bytes"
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
)

const defaultLlamaIdleTimeout = 45 * time.Second

// llamaRuntime manages a single on-demand llama-server sidecar process for
// local GGUF subtitle translation. It starts lazily on the first translation
// call, keeps warm for low-latency live subtitles, exposes its PID for
// performance monitoring, and shuts down after an idle period to free RAM/VRAM.
type llamaRuntime struct {
	mu          sync.Mutex
	cmd         *exec.Cmd
	done        chan struct{}
	pid         int
	modelPath   string
	baseURL     string
	idleTimer   *time.Timer
	idleTimeout time.Duration

	extraPIDsMu sync.Mutex
	extraPIDs   map[int]struct{}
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

// Ensure starts llama-server with modelPath if not already running with that
// model, waits for /health to report 200 OK, resets the idle timer, and returns
// its OpenAI-compatible base URL (http://127.0.0.1:<port>/v1).
func (r *llamaRuntime) Ensure(ctx context.Context, binPath, modelPath string) (string, error) {
	if binPath == "" {
		return "", errors.New("llama-server is not installed; download a local translation model in Settings › Translation")
	}
	if modelPath == "" {
		return "", errors.New("no local translation model installed; download one in Settings › Translation")
	}

	r.mu.Lock()
	if r.cmd != nil && r.modelPath == modelPath && r.aliveLocked() {
		r.resetIdleLocked()
		u := r.baseURL
		r.mu.Unlock()
		return u, nil
	}
	r.stopLocked()

	port, err := pickLoopbackPort()
	if err != nil {
		r.mu.Unlock()
		return "", fmt.Errorf("allocate llama-server port: %w", err)
	}
	args := []string{
		"-m", modelPath,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"-c", "4096",
		"-np", "2",
		"-t", strconv.Itoa(llamaThreads()),
		"-ngl", "auto",
		"--no-webui",
		"--cache-prompt",
	}
	cmd := exec.Command(binPath, args...)
	configureLlamaCmd(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		return "", fmt.Errorf("start llama-server: %w", err)
	}

	done := make(chan struct{})
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	r.cmd = cmd
	r.done = done
	r.pid = pid
	r.modelPath = modelPath
	r.baseURL = fmt.Sprintf("http://127.0.0.1:%d/v1", port)
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	r.resetIdleLocked()
	r.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		close(done)
		r.mu.Lock()
		if r.cmd == cmd {
			r.cmd = nil
			r.done = nil
			r.pid = 0
			r.modelPath = ""
			r.baseURL = ""
			if r.idleTimer != nil {
				r.idleTimer.Stop()
				r.idleTimer = nil
			}
		}
		r.mu.Unlock()
	}()

	if err := waitLlamaHealth(ctx, healthURL, done, &stderr); err != nil {
		r.Close()
		return "", err
	}
	return fmt.Sprintf("http://127.0.0.1:%d/v1", port), nil
}

func waitLlamaHealth(ctx context.Context, healthURL string, done <-chan struct{}, stderr *bytes.Buffer) error {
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

func (r *llamaRuntime) aliveLocked() bool {
	if r.done == nil {
		return false
	}
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

func (r *llamaRuntime) resetIdleLocked() {
	if r.idleTimeout <= 0 {
		return
	}
	if r.idleTimer != nil {
		r.idleTimer.Stop()
	}
	cmd := r.cmd
	r.idleTimer = time.AfterFunc(r.idleTimeout, func() {
		r.mu.Lock()
		if r.cmd == cmd {
			r.stopLocked()
		}
		r.mu.Unlock()
	})
}

func (r *llamaRuntime) stopLocked() {
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	cmd, done := r.cmd, r.done
	r.cmd, r.done, r.pid, r.modelPath, r.baseURL = nil, nil, 0, "", ""
	if cmd == nil {
		return
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

// Close terminates the running llama-server subprocess immediately.
func (r *llamaRuntime) Close() {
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
	if r.pid > 0 && r.aliveLocked() {
		out = append(out, r.pid)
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
