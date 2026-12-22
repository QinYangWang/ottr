package asr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ottr/internal/models"
	"ottr/internal/sysres"
)

// BenchmarkInput uses the same decoder and sample rate as file transcription.
func BenchmarkInput(ctx context.Context, path string) ([]float32, error) {
	var audio []float32
	err := decodePCM(ctx, path, func(p []float32) error {
		if len(audio)+len(p) > 16000*600 {
			return errors.New("benchmark clips must be at most ten minutes")
		}
		audio = append(audio, p...)
		return nil
	})
	if err == nil && len(audio) == 0 {
		err = errors.New("empty audio")
	}
	return audio, err
}

type BenchmarkEngine struct {
	Bin, VAD, Language string
	Model              models.ASRModel
	Tuning             Tuning
}

func (e BenchmarkEngine) Args(live bool) []string {
	if live {
		return crispASRStreamArgsWithTuning(e.Model, e.Language, e.VAD, e.Tuning)
	}
	return crispASRBaseArgsWithTuning(e.Model, e.Language, asrThreads(), e.VAD, e.Tuning)
}

// Offline includes the CLI startup, input conversion and final JSON parsing.
func (e BenchmarkEngine) Offline(ctx context.Context, audio []float32) ([]Segment, time.Duration, error) {
	dir, err := os.MkdirTemp("", "ottr-bench-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "source.wav")
	if err := writePCMToWav(path, func(write func([]float32) error) error { return write(audio) }); err != nil {
		return nil, 0, err
	}
	start := time.Now()
	segments, err := transcribeCrispASR(ctx, e.Bin, e.VAD, e.Model, e.Language, path, e.Tuning, nil, nil)
	return segments, time.Since(start), err
}

type BenchmarkEvent struct {
	LiveSubtitle
	AtMS int64
}

type BenchmarkStream struct {
	Events                      []BenchmarkEvent
	PeriodMS                    int64
	PeakMS, DroppedMS, PacerMS  float64
	CPUSeconds                  float64
	RoundRSS                    []uint64
}

// Replay sends 20 ms packets at wall clock speed. Rounds share one worker.
// Round boundaries include three seconds of silence for finalization.
func (e BenchmarkEngine) Replay(ctx context.Context, audio []float32, rounds int) (BenchmarkStream, error) {
	var out BenchmarkStream
	var mu sync.Mutex
	start := time.Now()
	w, err := startCrispASRStream(e.Bin, e.VAD, e.Model, e.Language, 16000, 1, e.Tuning, func(sub LiveSubtitle) {
		mu.Lock()
		defer mu.Unlock()
		out.Events = append(out.Events, BenchmarkEvent{sub, time.Since(start).Milliseconds()})
	}, nil)
	if err != nil {
		return out, err
	}
	s := w.(*crispasrLiveSink)
	defer s.Close()
	period := (len(audio)+319)/320 + 150
	out.PeriodMS = int64(period * 20)
	out.RoundRSS = make([]uint64, rounds)
	var packet [320 * 4]byte
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for n := range rounds * period {
		if n%50 == 0 || n%period == period-1 {
			i := n / period
			out.RoundRSS[i] = max(out.RoundRSS[i], sysres.ProcessByPID(s.cmd.Process.Pid).RSS)
		}
		base := n % period * 320
		clear(packet[:])
		for i := 0; i < 320 && base+i < len(audio); i++ {
			binary.LittleEndian.PutUint32(packet[i*4:], math.Float32bits(audio[base+i]))
		}
		due := start.Add(time.Duration(n+1) * 20 * time.Millisecond)
		timer.Reset(time.Until(due))
		select {
		case <-ctx.Done():
			return BenchmarkStream{}, ctx.Err()
		case <-s.done:
			return BenchmarkStream{}, fmt.Errorf("early ASR exit: %s", s.stderr.String())
		case <-timer.C:
		}
		out.PacerMS = max(out.PacerMS, float64(time.Since(due))/1e6)
		if _, err := s.Write(packet[:]); err != nil {
			return BenchmarkStream{}, err
		}
	}
	if err := s.Close(); err != nil {
		return out, err
	}
	s.mu.Lock()
	out.PeakMS, out.DroppedMS = float64(s.peak)/32, float64(s.dropped)/32
	s.mu.Unlock()
	out.CPUSeconds = (s.cmd.ProcessState.UserTime() + s.cmd.ProcessState.SystemTime()).Seconds()
	if !s.cmd.ProcessState.Success() {
		return out, fmt.Errorf("ASR exit %v: %s", s.cmd.ProcessState, s.stderr.String())
	}
	return out, nil
}
