package translate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ottr/internal/storage"
	"ottr/internal/workerstderr"
)

// fakeLlamaRuntime returns a runtime whose llama-server is a sleeping process
// and whose health check is ready (or immediate success when nil), started
// once per command call counted in starts.
func fakeLlamaRuntime(t *testing.T, starts *atomic.Int32, ready func(done <-chan struct{}) error) *llamaRuntime {
	t.Helper()
	r := newLlamaRuntime()
	r.command = func(string, ...string) *exec.Cmd {
		starts.Add(1)
		cmd := exec.Command(os.Args[0], "-test.run=^TestLlamaWaitingWorker$")
		cmd.Env = append(os.Environ(), "OTTR_TEST_LLAMA_WAIT=1")
		return cmd
	}
	r.wait = func(_ string, done <-chan struct{}, _ *workerstderr.Tail) error {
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

func TestLlamaWaitingWorker(t *testing.T) {
	if os.Getenv("OTTR_TEST_LLAMA_WAIT") == "1" {
		time.Sleep(30 * time.Second)
	}
}

func TestLlamaRuntimeCloseReapsAndRejectsEnsure(t *testing.T) {
	var starts atomic.Int32
	waiting := make(chan struct{})
	r := fakeLlamaRuntime(t, &starts, func(done <-chan struct{}) error {
		close(waiting)
		<-done
		return errors.New("worker exited")
	})
	t.Cleanup(r.Close)
	result := make(chan error, 1)
	go func() {
		_, err := r.Ensure(t.Context(), "llama-server", "first.gguf")
		result <- err
	}()
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	r.mu.Lock()
	run := r.run
	r.mu.Unlock()
	r.Close()
	select {
	case <-run.done:
		if run.cmd.ProcessState == nil {
			t.Fatal("worker exited without Wait completing")
		}
	default:
		t.Fatal("Close returned before Wait completed")
	}
	if err := <-result; !errors.Is(err, errLlamaClosed) {
		t.Fatalf("in-flight Ensure = %v, want %v", err, errLlamaClosed)
	}
	r.Stop()
	for _, model := range []string{"first.gguf", "another.gguf"} {
		if _, err := r.Ensure(t.Context(), "llama-server", model); !errors.Is(err, errLlamaClosed) {
			t.Fatalf("late Ensure = %v, want %v", err, errLlamaClosed)
		}
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("launched %d workers, want 1", got)
	}
}

func TestLlamaRuntimeStderrTail(t *testing.T) {
	const marker = "model failed to load"
	r := newLlamaRuntime()
	r.command = func(string, ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLlamaStderrWorker$")
		cmd.Env = append(os.Environ(), "OTTR_TEST_LLAMA_STDERR=1")
		return cmd
	}
	r.wait = func(url string, done <-chan struct{}, stderr *workerstderr.Tail) error {
		<-done
		tail := stderr.String()
		if len(tail) != workerstderr.Capacity || tail[len(tail)-len(marker)-1:] != marker+"\n" {
			return errors.New("missing bounded stderr tail")
		}
		return waitLlamaHealth(t.Context(), url, done, stderr)
	}
	defer r.Close()
	if _, err := r.Ensure(t.Context(), "llama-server", "model.gguf"); err == nil || !strings.HasSuffix(err.Error(), marker) {
		t.Fatalf("Ensure error = %v; want trailing worker diagnostic", err)
	}
}

func TestLlamaStderrWorker(t *testing.T) {
	if os.Getenv("OTTR_TEST_LLAMA_STDERR") != "1" {
		return
	}
	chunk := strings.Repeat("x", 32<<10)
	for range 96 {
		_, _ = os.Stderr.WriteString(chunk)
	}
	_, _ = os.Stderr.WriteString("\nmodel failed to load\n")
	os.Exit(1)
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
