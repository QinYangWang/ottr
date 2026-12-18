package translate

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ottr/internal/storage"
)

// fakeLlamaRuntime returns a runtime whose llama-server is a sleeping process
// and whose health check is ready (or immediate success when nil), started
// once per command call counted in starts.
func fakeLlamaRuntime(t *testing.T, starts *atomic.Int32, ready func(done <-chan struct{}) error) *llamaRuntime {
	t.Helper()
	r := newLlamaRuntime()
	r.command = func(string, ...string) *exec.Cmd {
		starts.Add(1)
		return exec.Command("sleep", "30")
	}
	r.wait = func(_ string, done <-chan struct{}, _ *bytes.Buffer) error {
		if ready != nil {
			return ready(done)
		}
		select {
		case <-done:
			return errors.New("llama-server exited during startup")
		default:
			return nil
		}
	}
	return r
}

// The local translation model is only kept warm while lines keep coming: five
// seconds after the last translation its process is gone, so the ~1.3 GB it
// holds is back with the OS.
func TestLlamaRuntimeStopsAfterIdleTimeout(t *testing.T) {
	if defaultLlamaIdleTimeout != 5*time.Second {
		t.Fatalf("idle timeout = %v, want 5s", defaultLlamaIdleTimeout)
	}
	var starts atomic.Int32
	r := fakeLlamaRuntime(t, &starts, nil)
	r.idleTimeout = 60 * time.Millisecond
	url, err := r.Ensure(context.Background(), "/bin/llama-server", "/models/translate.gguf")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if url == "" || len(r.WorkerPIDs()) != 1 {
		t.Fatalf("Ensure returned url %q with pids %v", url, r.WorkerPIDs())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(r.WorkerPIDs()) > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if pids := r.WorkerPIDs(); len(pids) != 0 {
		t.Fatalf("llama-server outlived its idle timeout: pids %v", pids)
	}
	if got := starts.Load(); got != 1 {
		t.Errorf("started %d processes, want 1", got)
	}
}

// A request arriving while the model is still loading waits for that same
// process instead of launching a second one.
func TestLlamaRuntimeEnsureSharesOneStart(t *testing.T) {
	var starts atomic.Int32
	release := make(chan struct{})
	r := fakeLlamaRuntime(t, &starts, func(done <-chan struct{}) error {
		select {
		case <-release:
			return nil
		case <-done:
			return errors.New("llama-server exited during startup")
		}
	})
	var wg sync.WaitGroup
	urls := make([]string, 2)
	errs := make([]error, 2)
	for i := range urls {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			urls[i], errs[i] = r.Ensure(context.Background(), "/bin/llama-server", "/models/translate.gguf")
		}(i)
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	for i := range urls {
		if errs[i] != nil {
			t.Fatalf("Ensure %d: %v", i, errs[i])
		}
		if urls[i] == "" || urls[i] != urls[0] {
			t.Errorf("Ensure %d returned %q, other %q", i, urls[i], urls[0])
		}
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("started %d llama-server processes, want 1", got)
	}
	r.Close()
}

// A start that never becomes healthy fails its callers and leaves nothing
// running.
func TestLlamaRuntimeFailedStartLeavesNothing(t *testing.T) {
	var starts atomic.Int32
	r := fakeLlamaRuntime(t, &starts, func(done <-chan struct{}) error {
		return errors.New("llama-server exited during startup")
	})
	if _, err := r.Ensure(context.Background(), "/bin/llama-server", "/models/translate.gguf"); err == nil {
		t.Fatal("Ensure succeeded with a failed health check")
	}
	if pids := r.WorkerPIDs(); len(pids) != 0 {
		t.Fatalf("a failed start left pids %v", pids)
	}
}

// PrepareLocal does nothing while another provider is selected: no process is
// started for a local model that is not in use.
func TestPrepareLocalOnlyForLocalProvider(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "translate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewService(nil, nil, nil)
	s.Open(db)
	s.PrepareLocal() // default provider is Index-Translate
	if pids := s.llama.WorkerPIDs(); len(pids) != 0 {
		t.Fatalf("PrepareLocal started a process for provider %q: pids %v", s.GetSettings().Provider, pids)
	}
}

// Acquire pins llama-server for a long request (a local summary): the idle
// timer does not stop it until release, then the usual idle timeout resumes.
func TestLlamaRuntimeAcquirePinsUntilRelease(t *testing.T) {
	var starts atomic.Int32
	r := fakeLlamaRuntime(t, &starts, nil)
	r.idleTimeout = 40 * time.Millisecond
	_, release, err := r.Acquire(context.Background(), "/bin/llama-server", "/models/qwen.gguf")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	if pids := r.WorkerPIDs(); len(pids) != 1 {
		t.Fatalf("llama-server stopped while pinned: pids %v", pids)
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(r.WorkerPIDs()) > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if pids := r.WorkerPIDs(); len(pids) != 0 {
		t.Fatalf("llama-server outlived release + idle timeout: pids %v", pids)
	}
}
