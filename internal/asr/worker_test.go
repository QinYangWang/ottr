package asr

import (
	"bytes"
	"context"
	"math"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if MaybeRunWorker() {
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestWorkerFrameRoundTrip(t *testing.T) {
	in := workerReq{
		Op:       opDecodeBatch,
		Language: "Japanese",
		Rate:     16000,
		Lengths:  []int{3, 2},
	}
	floats := []float32{0.1, -0.5, 0.999, 0.0, math.SmallestNonzeroFloat32}

	var buf bytes.Buffer
	if err := writeFrame(&buf, in, floats); err != nil {
		t.Fatalf("writeFrame: %v", err)
	}
	var out workerReq
	gotFloats, err := readFrame(&buf, &out)
	if err != nil {
		t.Fatalf("readFrame: %v", err)
	}
	if out.Op != in.Op || out.Language != in.Language || out.Rate != in.Rate || len(out.Lengths) != len(in.Lengths) {
		t.Fatalf("meta mismatch: got %+v, want %+v", out, in)
	}
	if len(gotFloats) != len(floats) {
		t.Fatalf("float len = %d, want %d", len(gotFloats), len(floats))
	}
	for i := range floats {
		if gotFloats[i] != floats[i] {
			t.Fatalf("float[%d] = %g, want %g", i, gotFloats[i], floats[i])
		}
	}
}

func TestWorkerLifecycleAndUnknownOp(t *testing.T) {
	w, err := startWorker()
	if err != nil {
		t.Fatalf("startWorker: %v", err)
	}
	defer w.close()

	if !w.alive() || w.pid() == 0 {
		t.Fatalf("expected live worker with nonzero pid, got alive=%v pid=%d", w.alive(), w.pid())
	}
	if _, _, err := w.call(workerReq{Op: "nonexistent"}, nil); err == nil {
		t.Fatal("expected error for unknown op, got nil")
	}
	if !w.alive() {
		t.Fatal("worker died on handled error")
	}
	w.close()
	if w.alive() {
		t.Fatal("worker still alive after close")
	}
}

func TestWorkerRealModelReclaimsOnIdle(t *testing.T) {
	svc, mdl, wav := realASR(t)
	svc.pool.idleTimeout = 150 * time.Millisecond
	defer svc.Close()

	// First run spawns worker and loads the real model inside it.
	segs1, err := recognizeMediaStream(context.Background(), &svc.pool, mdl, "", wav, 0, svc.VADModel(), nil)
	if err != nil {
		t.Fatalf("first recognizeMediaStream: %v", err)
	}
	if len(segs1) == 0 {
		t.Fatal("first recognizeMediaStream returned no segments")
	}
	pid1 := svc.pool.workerPID()
	if pid1 == 0 {
		t.Fatal("expected active worker PID after first recognition")
	}
	t.Logf("worker spawned with pid=%d, segments=%d", pid1, len(segs1))

	// Wait past idleTimeout: worker must exit so OS reclaims 100% of its RSS.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && svc.pool.workerPID() != 0 {
		time.Sleep(25 * time.Millisecond)
	}
	if pid := svc.pool.workerPID(); pid != 0 {
		t.Fatalf("worker pid=%d still running after idle timeout", pid)
	}

	// Second run must transparently spawn a fresh worker subprocess.
	segs2, err := recognizeMediaStream(context.Background(), &svc.pool, mdl, "", wav, 0, svc.VADModel(), nil)
	if err != nil {
		t.Fatalf("second recognizeMediaStream: %v", err)
	}
	if len(segs2) == 0 {
		t.Fatal("second recognizeMediaStream returned no segments")
	}
	pid2 := svc.pool.workerPID()
	if pid2 == 0 || pid2 == pid1 {
		t.Fatalf("expected new worker PID after respawn, got pid2=%d (pid1=%d)", pid2, pid1)
	}
	t.Logf("worker respawned with pid=%d, segments=%d", pid2, len(segs2))
}

func TestLivePoolIsolatedFromOfflinePool(t *testing.T) {
	svc := NewService(nil, nil, nil)
	if got := svc.livePool.numThreads(); got != liveThreads() {
		t.Fatalf("livePool threads = %d, want %d", got, liveThreads())
	}
	if got := svc.livePool.timeout(); got != liveRecognizerIdle {
		t.Fatalf("livePool idle timeout = %v, want %v", got, liveRecognizerIdle)
	}
	if got := svc.pool.numThreads(); got != asrThreads() {
		t.Fatalf("offline pool threads = %d, want %d", got, asrThreads())
	}
	if got := svc.pool.timeout(); got != recognizerIdle {
		t.Fatalf("offline pool idle timeout = %v, want %v", got, recognizerIdle)
	}
	svc.setLibPath("/fake/libsherpa-onnx-c-api.dylib")
	if svc.pool.libPath != "/fake/libsherpa-onnx-c-api.dylib" || svc.livePool.libPath != "/fake/libsherpa-onnx-c-api.dylib" {
		t.Fatalf("setLibPath did not propagate to both pools: offline=%q live=%q", svc.pool.libPath, svc.livePool.libPath)
	}
	// Closing the service must release both pools without panicking.
	svc.Close()
}
