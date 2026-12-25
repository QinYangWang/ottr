package capture

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

type stubPCMRecorder struct {
	startErr error
	starts   atomic.Int32
	stops    atomic.Int32
	closes   atomic.Int32
}

func (r *stubPCMRecorder) Start() error { r.starts.Add(1); return r.startErr }
func (r *stubPCMRecorder) Stop() error  { r.stops.Add(1); return nil }
func (r *stubPCMRecorder) Close() error { r.closes.Add(1); return nil }

func TestAudioCapturePluginOptionsAndLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		loopback bool
	}{
		{"microphone", false},
		{"system loopback", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotOpts audiocapture.Options
			rec := &stubPCMRecorder{}
			legacyCalled := false
			hooks := audioHooks{
				pluginLoopback: true,
				openRecorder: func(opts audiocapture.Options) (pcmRecorder, error) {
					gotOpts = opts
					return rec, nil
				},
				legacy: func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error) {
					legacyCalled = true
					return nil, errors.New("unexpected fallback")
				},
			}

			var mu sync.Mutex
			var gotName string
			var gotSamples []float32
			st, err := startAudioStreamWithHooks(tc.loopback, "dev-1", newLiveFeed(nil),
				func(name string, pcm []float32, _, _ int) {
					mu.Lock()
					gotName = name
					gotSamples = append([]float32(nil), pcm...)
					mu.Unlock()
				}, hooks)
			if err != nil {
				t.Fatalf("startAudioStreamWithHooks: %v", err)
			}
			if legacyCalled {
				t.Fatal("legacy fallback ran despite healthy plugin capture")
			}
			if gotOpts.SystemAudio != tc.loopback || gotOpts.DeviceID != "dev-1" ||
				gotOpts.Format.SampleRate != mixRate || gotOpts.Format.Channels != 2 {
				t.Fatalf("unexpected plugin options: %+v", gotOpts)
			}
			if gotOpts.HighPass != !tc.loopback {
				t.Fatalf("HighPass = %v for loopback=%v; want mic only", gotOpts.HighPass, tc.loopback)
			}
			if tc.loopback && !slices.Contains(gotOpts.ExcludePIDs, os.Getpid()) {
				t.Fatalf("loopback ExcludePIDs = %v, want own pid %d excluded", gotOpts.ExcludePIDs, os.Getpid())
			}

			gotOpts.OnSamples([]float32{0.25, -0.25}, audiocapture.FrameInfo{Format: audiocapture.PresetStudio})
			mu.Lock()
			name, samples := gotName, gotSamples
			mu.Unlock()
			if len(samples) != 2 || samples[0] != 0.25 {
				t.Fatalf("OnSamples not forwarded: %v", samples)
			}
			wantName := "mic"
			if tc.loopback {
				wantName = "system"
			}
			if name != wantName {
				t.Fatalf("stream name = %q, want %q", name, wantName)
			}

			// Mid-stream errors are reported once on failCh and never block.
			wantErr := errors.New("device unplugged")
			gotOpts.OnError(wantErr)
			gotOpts.OnError(errors.New("duplicate error"))
			select {
			case err := <-st.failCh:
				if !errors.Is(err, wantErr) {
					t.Fatalf("failCh got %v, want %v", err, wantErr)
				}
			case <-time.After(time.Second):
				t.Fatal("OnError did not reach failCh")
			}

			st.stop()
			st.stop()
			if rec.starts.Load() != 1 || rec.stops.Load() != 1 || rec.closes.Load() != 1 {
				t.Fatalf("recorder lifecycle starts/stops/closes = %d/%d/%d, want 1/1/1",
					rec.starts.Load(), rec.stops.Load(), rec.closes.Load())
			}
		})
	}
}

func TestAudioCaptureFallbackPolicy(t *testing.T) {
	wantPlugin := errors.New("plugin rejected format")
	wantNative := errors.New("native unavailable")

	t.Run("plugin open failure falls back", func(t *testing.T) {
		legacyCalled := false
		st, err := startAudioStreamWithHooks(true, "spk-1", nil, nil, audioHooks{
			pluginLoopback: true,
			openRecorder: func(audiocapture.Options) (pcmRecorder, error) {
				return nil, wantPlugin
			},
			legacy: func(loopback bool, id string, _ *liveFeed, _ func(string, []float32, int, int)) (*audioStream, error) {
				legacyCalled = loopback && id == "spk-1"
				return &audioStream{stop: func() {}}, nil
			},
		})
		if err != nil || st == nil || !legacyCalled {
			t.Fatalf("fallback did not recover: st=%v legacy=%v err=%v", st, legacyCalled, err)
		}
	})

	t.Run("plugin start failure closes partial recorder before fallback", func(t *testing.T) {
		rec := &stubPCMRecorder{startErr: wantPlugin}
		st, err := startAudioStreamWithHooks(false, "mic-1", nil, nil, audioHooks{
			pluginLoopback: true,
			openRecorder:   func(audiocapture.Options) (pcmRecorder, error) { return rec, nil },
			legacy: func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error) {
				return &audioStream{stop: func() {}}, nil
			},
		})
		if err != nil || st == nil {
			t.Fatalf("fallback failed: %v", err)
		}
		if rec.starts.Load() != 1 || rec.stops.Load() != 1 || rec.closes.Load() != 1 {
			t.Fatalf("failed Start leaked recorder: %d/%d/%d", rec.starts.Load(), rec.stops.Load(), rec.closes.Load())
		}
	})

	t.Run("macOS without Process Tap skips plugin loopback", func(t *testing.T) {
		pluginCalled, legacyCalled := false, false
		_, err := startAudioStreamWithHooks(true, "system", nil, nil, audioHooks{
			pluginLoopback: false,
			openRecorder: func(audiocapture.Options) (pcmRecorder, error) {
				pluginCalled = true
				return nil, wantPlugin
			},
			legacy: func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error) {
				legacyCalled = true
				return &audioStream{stop: func() {}}, nil
			},
		})
		if err != nil || pluginCalled || !legacyCalled {
			t.Fatalf("plugin=%v legacy=%v err=%v, want direct native SCK path", pluginCalled, legacyCalled, err)
		}
	})

	t.Run("both paths failing preserves both causes", func(t *testing.T) {
		_, err := startAudioStreamWithHooks(true, "system", nil, nil, audioHooks{
			pluginLoopback: true,
			openRecorder:   func(audiocapture.Options) (pcmRecorder, error) { return nil, wantPlugin },
			legacy: func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error) {
				return nil, wantNative
			},
		})
		if !errors.Is(err, wantPlugin) || !errors.Is(err, wantNative) {
			t.Fatalf("combined error = %v, want both causes", err)
		}
	})
}

func TestAudioDevicesFromPluginOrdersDefaults(t *testing.T) {
	spk, mic, hasSystem := audioDevicesFromPlugin([]audiocapture.Device{
		{ID: "m2", Name: "Second Mic", Kind: audiocapture.KindMicrophone},
		{ID: "m1", Name: "Default Mic", Kind: audiocapture.KindMicrophone, IsDefault: true},
		{ID: "s2", Name: "Other Loop", Kind: audiocapture.KindSystem},
		{ID: "s1", Name: "System Audio", Kind: audiocapture.KindSystem, IsDefault: true},
	})
	if !hasSystem || len(spk) != 2 || spk[0].ID != "s1" || len(mic) != 2 || mic[0].ID != "m1" {
		t.Fatalf("unexpected device ordering: spk=%+v mic=%+v hasSystem=%v", spk, mic, hasSystem)
	}
}

// scriptedPluginStream feeds one real chunk into audiocapture's DSP pipeline,
// then blocks like an idle hardware device until Close unblocks it.
type scriptedPluginStream struct {
	format  audiocapture.Format
	samples []float32
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	offset  int
}

func (s *scriptedPluginStream) Format() audiocapture.Format { return s.format }
func (s *scriptedPluginStream) Read(dst []float32) (int, error) {
	s.mu.Lock()
	if s.offset < len(s.samples) {
		n := copy(dst, s.samples[s.offset:])
		s.offset += n
		s.mu.Unlock()
		return n, nil
	}
	s.mu.Unlock()
	<-s.done
	return 0, io.EOF
}
func (s *scriptedPluginStream) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

func TestAudioCaptureIntegratesRealPluginRecorderAndResampler(t *testing.T) {
	// 24 kHz mono 1 kHz tone -> audiocapture high-passes and resamples to 48 kHz stereo.
	pcm := make([]float32, 24000) // 1 s at 24 kHz mono
	for i := range pcm {
		pcm[i] = 0.5 * float32(math.Sin(2*math.Pi*1000*float64(i)/24000))
	}
	backend := audiocapture.NewFakeBackend(
		[]audiocapture.Device{{ID: "fake", Name: "Fake", Kind: audiocapture.KindMicrophone}},
		func(audiocapture.StreamRequest) (audiocapture.Stream, error) {
			return &scriptedPluginStream{
				format:  audiocapture.Format{SampleRate: 24000, Channels: 1},
				samples: pcm,
				done:    make(chan struct{}),
			}, nil
		})

	got := make(chan []float32, 8)
	hooks := audioHooks{
		openRecorder: func(opts audiocapture.Options) (pcmRecorder, error) {
			opts.Backend = backend
			return audiocapture.Open(opts)
		},
	}
	st, err := startAudioStreamWithHooks(false, "fake", newLiveFeed(nil), func(_ string, samples []float32, rate, ch int) {
		if rate == mixRate && ch == 2 && len(samples) > 0 {
			cp := append([]float32(nil), samples...)
			select {
			case got <- cp:
			default:
			}
		}
	}, hooks)
	if err != nil {
		t.Fatalf("plugin open: %v", err)
	}
	defer st.stop()

	timeout := time.After(2 * time.Second)
	var collected []float32
	for len(collected) < 4096 {
		select {
		case out := <-got:
			collected = append(collected, out...)
		case <-timeout:
			t.Fatalf("plugin recorder delivered %d samples, wanted >= 4096 within 2s", len(collected))
		}
	}
	// Interleaved stereo: steady-state L/R carry the same signal with audible energy.
	var sumSq float64
	for _, v := range collected[960:4096] {
		sumSq += float64(v * v)
	}
	for i := 960; i+1 < 4096; i += 2 {
		if collected[i] != collected[i+1] {
			t.Fatalf("L/R differ at frame %d: %v vs %v", i/2, collected[i], collected[i+1])
		}
	}
	if rms := math.Sqrt(sumSq / float64((4096-960)/2)); rms < 0.2 || rms > 0.5 {
		t.Fatalf("resampled 0.5-amplitude tone RMS = %.3f, want ~0.35", rms)
	}
	st.stop() // idempotent Stop + Close on the real plugin recorder
}

func TestMyGoInfoPlistDeclaresAudioCaptureUsage(t *testing.T) {
	raw, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		MacOS struct {
			InfoPlist map[string]string `json:"infoPlist"`
		} `json:"macos"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.MacOS.InfoPlist["NSAudioCaptureUsageDescription"] == "" {
		t.Fatal("mygo.json macos.infoPlist is missing NSAudioCaptureUsageDescription")
	}
}

func TestSessionAudioFailureRecorded(t *testing.T) {
	ch := make(chan error, 1)
	sess := &session{audio: []*audioStream{{failCh: ch}, {}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess.watchAudio(ctx)

	want := errors.New("microphone disconnected")
	ch <- want
	deadline := time.Now().Add(time.Second)
	for sess.cause() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if err := sess.cause(); err == nil || !errors.Is(err, want) {
		t.Fatalf("session cause = %v, want wrapped %v", sess.cause(), want)
	}
}
