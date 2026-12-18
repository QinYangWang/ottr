package asr

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"ottr/internal/models"
	"ottr/internal/workerstderr"
)

func TestCrispASRWorker(t *testing.T) {
	marker := os.Getenv("OTTR_TEST_CRISP_WORKER")
	if marker == "" {
		return
	}
	chunk := strings.Repeat("x", 32<<10)
	for range 96 {
		_, _ = os.Stderr.WriteString(chunk)
	}
	_, _ = os.Stderr.WriteString("\nlast worker error\n")
	fmt.Fprintln(os.Stdout, `{"type":"partial","utterance_id":1,"t0":0,"t1":1,"text":"first draft"}`)
	var resume [1]byte
	if _, err := io.ReadFull(os.Stdin, resume[:]); err != nil {
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, `{"type":"final","utterance_id":1,"t0":0,"t1":2,"text":"the final subtitle"}`)
	_ = os.Stdout.Close()
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func TestCrispASRDrainsFinalBeforeReapingWorker(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "stdout-closed")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrispASRWorker$")
	cmd.Env = append(os.Environ(), "OTTR_TEST_CRISP_WORKER="+marker, "GORACE=atexit_sleep_ms=0")
	events := make(chan LiveSubtitle, 2)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	reaped := make(chan struct{})
	sink, err := startCrispASRStreamCommand(cmd, 16000, 1, DefaultTuning(), func(sub LiveSubtitle) {
		events <- sub
		if !sub.Final {
			<-release
		}
	}, func(int) func() { return func() { close(reaped) } })
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	defer unblock()
	select {
	case partial := <-events:
		if partial.Final || partial.Text != "first draft" {
			t.Fatalf("wrong first subtitle: %+v", partial)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no partial subtitle")
	}
	if _, err := sink.stdin.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		} else if !os.IsNotExist(err) || time.Now().After(deadline) {
			t.Fatalf("worker did not write the final subtitle and close stdout: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-reaped:
		t.Fatal("Wait completed while stdout still held the unread final subtitle")
	case <-time.After(200 * time.Millisecond):
	}
	unblock()
	select {
	case <-sink.done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker was not reaped after stdout was drained")
	}
	if cmd.ProcessState == nil || !cmd.ProcessState.Success() {
		t.Fatalf("worker process state = %v, want successful exit", cmd.ProcessState)
	}
	select {
	case final := <-events:
		if !final.Final || final.Text != "the final subtitle" {
			t.Fatalf("wrong final subtitle: %+v", final)
		}
	default:
		t.Fatal("worker was reaped before delivering its final subtitle")
	}
	if tail := sink.stderr.String(); len(tail) != workerstderr.Capacity || !strings.HasSuffix(tail, "\nlast worker error\n") {
		t.Fatalf("live stderr tail len = %d; trailing error present: %t", len(tail), strings.HasSuffix(tail, "last worker error\n"))
	}
}

func TestCrispASROfflineReportsTrailingStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("offline worker fixture is a shell script")
	}
	worker := filepath.Join(t.TempDir(), "crispasr")
	const script = "#!/bin/sh\nhead -c 3145728 /dev/zero >&2\nprintf '\\nlast offline error\\n' >&2\nexit 1\n"
	if err := os.WriteFile(worker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := transcribeCrispASR(ctx, worker, "", models.ASRModel{GGUF: "model.gguf"}, "", writeTestWav(t, 1), DefaultTuning(), nil, nil)
	if err == nil || !strings.HasSuffix(err.Error(), "last offline error)") {
		t.Fatalf("offline transcription did not report its trailing error: %v", err)
	}
}
