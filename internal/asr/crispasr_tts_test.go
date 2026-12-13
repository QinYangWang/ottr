package asr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestCrispTTSProcess(t *testing.T) {
	args := os.Args
	i := slices.Index(args, "--")
	if i < 0 {
		return
	}
	args = args[i+1:]
	flags := []string{"--server", "--backend", "piper", "-m", "auto", "--host", "127.0.0.1", "--port"}
	if len(args) != len(flags)+6 || !slices.Equal(args[:len(flags)], flags) ||
		!slices.Equal(args[len(flags)+1:], []string{"-t", "2", "--no-punctuation", "-l", "en"}) {
		t.Fatalf("unexpected arguments: %v", args)
	}
	mode := os.Getenv("OTTR_TEST_CRISP_TTS")
	if mode == "exit" {
		fmt.Fprint(os.Stdout, strings.Repeat("x", 256<<10))
		fmt.Fprint(os.Stderr, "old diagnostic\n"+strings.Repeat("y", 256<<10)+"\nrecent diagnostic")
		os.Exit(2)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:"+args[len(flags)])
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	err = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			if mode == "disconnect" {
				fmt.Fprintln(os.Stderr, "speech worker disconnected")
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
				return
			}
			fmt.Fprint(w, "RIFF....WAVE")
			return
		}
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"status":"ok","backend":"piper"}`)
	}))
	t.Fatal(err)
}

func testCrispTTSServer(t *testing.T, mode string) (*CrispTTSServer, *atomic.Int32) {
	t.Helper()
	var starts atomic.Int32
	s := &CrispTTSServer{
		backend: "piper",
		resolve: func() (string, error) { return os.Args[0], nil },
		command: func(bin string, args ...string) *exec.Cmd {
			n := starts.Add(1)
			childMode := mode
			if mode == "disconnect-once" {
				childMode = ""
				if n == 1 {
					childMode = "disconnect"
				}
			}
			cmd := exec.Command(bin, append([]string{"-test.run=^TestCrispTTSProcess$", "--"}, args...)...)
			cmd.Env = append(os.Environ(), "OTTR_TEST_CRISP_TTS="+childMode)
			return cmd
		},
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, &starts
}

func TestCrispTTSJapaneseArgs(t *testing.T) {
	args := crispTTSArgs("irodori-tts", 8080)
	want := []string{"--server", "--backend", "irodori-tts", "-m", "auto", "--host", "127.0.0.1", "--port", "8080",
		"-t", "2", "--no-punctuation", "-l", "ja", "--tts-steps", "8"}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %v; want %v", args, want)
	}
}

func TestCrispTTSStartsReusesAndCloses(t *testing.T) {
	s, starts := testCrispTTSServer(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.BaseURL(canceled); !errors.Is(err, context.Canceled) || starts.Load() != 0 {
		t.Fatalf("pre-canceled startup: %v, starts = %d", err, starts.Load())
	}
	type result struct {
		url string
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			url, err := s.BaseURL(ctx)
			results <- result{url, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || first != second || !strings.HasPrefix(first.url, "http://127.0.0.1:") ||
		!strings.HasSuffix(first.url, "/v1") || starts.Load() != 1 {
		t.Fatalf("startup: %+v, %+v, starts = %d", first, second, starts.Load())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimSuffix(strings.TrimPrefix(first.url, "http://"), "/v1")
	if conn, err := net.DialTimeout("tcp4", host, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("sidecar is still listening after Close")
	}
	if _, err := s.BaseURL(ctx); err == nil || starts.Load() != 1 {
		t.Fatalf("closed startup: %v, starts = %d", err, starts.Load())
	}
}

func TestCrispTTSProcessExitAndRetry(t *testing.T) {
	s, starts := testCrispTTSServer(t, "exit")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for want := int32(1); want <= 2; want++ {
		if _, err := s.BaseURL(ctx); err == nil || !strings.Contains(err.Error(), "exited before readiness") || starts.Load() != want {
			t.Fatalf("startup = %v, starts = %d; want %d", err, starts.Load(), want)
		} else if _, tail, ok := strings.Cut(err.Error(), "CrispASR stderr:\n"); !ok ||
			strings.Contains(tail, "old diagnostic") || !strings.Contains(tail, "recent diagnostic") || len(tail) != 4096 {
			t.Fatalf("did not capture the bounded stderr tail (tail length: %d)", len(tail))
		}
	}
}

func TestCrispTTSSpeechReconnect(t *testing.T) {
	for _, mode := range []string{"disconnect-once", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			s, starts := testCrispTTSServer(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var requests int
			got, err := s.Synthesize(ctx, func(url string) ([]byte, error) {
				requests++
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/audio/speech", nil)
				if err != nil {
					return nil, err
				}
				req.Close = true
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					return nil, err
				}
				defer resp.Body.Close()
				return io.ReadAll(resp.Body)
			})
			if starts.Load() != 2 || requests != 2 {
				t.Fatalf("started %d sidecars for %d requests", starts.Load(), requests)
			}
			if mode == "disconnect-once" {
				if err != nil || string(got) != "RIFF....WAVE" {
					t.Fatalf("speech = %q, %v", got, err)
				}
			} else if !errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "speech worker disconnected") {
				t.Fatalf("persistent disconnect missing cause or stderr: %v", err)
			}
		})
	}
}

func TestCrispTTSSpeechSerializes(t *testing.T) {
	s, starts := testCrispTTSServer(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	active, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		_, err := s.Synthesize(ctx, func(string) ([]byte, error) {
			close(active)
			<-release
			return nil, nil
		})
		first <- err
	}()
	defer func() {
		close(release)
		if err := <-first; err != nil {
			t.Errorf("first synthesis: %v", err)
		}
	}()
	select {
	case <-active:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waitCtx, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err := s.Synthesize(waitCtx, func(string) ([]byte, error) {
		t.Error("a second request entered while the first was active")
		return nil, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || starts.Load() != 1 {
		t.Fatalf("queued request: %v, starts = %d", err, starts.Load())
	}
}

func TestCrispTTSSpeechErrorDoesNotRestart(t *testing.T) {
	s, starts := testCrispTTSServer(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rejected := errors.New("speech rejected")
	_, err := s.Synthesize(ctx, func(string) ([]byte, error) { return nil, rejected })
	if !errors.Is(err, rejected) || starts.Load() != 1 {
		t.Fatalf("speech failure = %v, starts = %d", err, starts.Load())
	}
}

func TestCrispTTSWinsockReset(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	if !crispTTSDisconnected(fmt.Errorf("wsarecv: %w", syscall.Errno(10054))) {
		t.Fatal("Winsock connection reset was not recognized")
	}
}

func TestCrispTTSStartupCancellation(t *testing.T) {
	resolving, release := make(chan struct{}), make(chan struct{})
	s, _ := testCrispTTSServer(t, "")
	resolve := s.resolve
	s.resolve = func() (string, error) {
		close(resolving)
		<-release
		return resolve()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := s.BaseURL(ctx)
		result <- err
	}()
	select {
	case <-resolving:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("startup did not begin")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("startup cancellation = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("canceled request continued waiting")
	}
	close(release)
}
