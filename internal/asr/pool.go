package asr

import (
	"runtime"
	"sync"
	"time"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// asrThreads picks the ONNX Runtime intra-op thread count for this machine:
// enough cores to keep throughput high without saturating 100% of the CPU or
// starving the desktop when diarization runs alongside it.
func asrThreads() int { return asrThreadsFor(runtime.NumCPU()) }

func asrThreadsFor(cpus int) int {
	return min(6, max(2, cpus/2))
}

// liveThreads picks the ONNX Runtime thread count for 1x real-time live
// subtitles: 2 threads easily keep up with live SenseVoice decoding while
// avoiding the extra per-thread ONNX Runtime memory arenas of offline batching.
func liveThreads() int { return 2 }

// diarizeThreads picks the ONNX Runtime thread count for speaker diarization
// when running concurrently alongside ASR so combined threads stay below the
// machine's logical core count.
func diarizeThreads() int { return diarizeThreadsFor(runtime.NumCPU()) }

func diarizeThreadsFor(cpus int) int {
	return min(4, max(2, cpus/3))
}

// recognizerIdle is how long a loaded offline model is kept after a job ends
// before exiting the worker subprocess so ONNX Runtime memory returns to the OS.
// liveRecognizerIdle is shorter because live subtitles use a separate 2-thread
// pool that is not reused by offline transcription.
const (
	recognizerIdle     = 20 * time.Second
	liveRecognizerIdle = 10 * time.Second
)

// recognizers keeps one loaded recognizer per model directory, so that a
// recording's live transcript and the full pass over the same file do not load
// the model twice. When worker mode is enabled (cmd/studio), the model lives
// inside an isolated subprocess whose exit returns 100% of ONNX Runtime's
// memory to the OS once idle.
type recognizers struct {
	mu          sync.Mutex
	dir         string
	lang        string
	libPath     string
	crispPath   string
	worker      *workerClient
	crisp       *crispasrClient
	rec         *native.OfflineRecognizer
	used        int
	idle        *time.Timer
	idleTimeout time.Duration // 0 uses recognizerIdle
	threads     int           // 0 uses asrThreads()
}

func (p *recognizers) numThreads() int {
	if p.threads > 0 {
		return p.threads
	}
	return asrThreads()
}

func (p *recognizers) timeout() time.Duration {
	if p.idleTimeout > 0 {
		return p.idleTimeout
	}
	return recognizerIdle
}

func (p *recognizers) setLibPath(path string) {
	p.mu.Lock()
	p.libPath = path
	p.mu.Unlock()
}

func (p *recognizers) setCrispASRPath(path string) {
	p.mu.Lock()
	p.crispPath = path
	p.mu.Unlock()
}

func (p *recognizers) effectiveLibPathLocked() string {
	if p.libPath != "" {
		return p.libPath
	}
	return getDefaultWorkerLib()
}

// borrow returns a recognizer for mdl, loading it when none is held for that
// directory and language, and a function that gives it back. A different model
// or language replaces the one held: a process that switches models is already
// paying for a load.
func (p *recognizers) borrow(mdl models.ASRModel, lang string) (recognizer, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	cfgLang := recognizerLanguage(mdl.Kind, lang)
	if mdl.IsCrispASR() {
		// Release any resident sherpa worker/recognizer so both engines never overlap in RAM.
		if p.worker != nil {
			p.worker.close()
			p.worker = nil
		}
		if p.rec != nil {
			p.rec.Destroy()
			p.rec = nil
		}
		if p.crisp != nil && (!p.crisp.alive() || p.crisp.backend != mdl.Backend) {
			p.crisp.close()
			p.crisp, p.dir, p.lang = nil, "", ""
		}
		if p.crisp == nil {
			c, err := startCrispASR(p.crispPath, mdl, p.numThreads())
			if err != nil {
				return nil, nil, err
			}
			p.crisp, p.dir, p.lang = c, mdl.Dir, cfgLang
		} else if p.dir != mdl.Dir {
			if err := p.crisp.loadModel(mdl); err != nil {
				p.crisp.close()
				c, startErr := startCrispASR(p.crispPath, mdl, p.numThreads())
				if startErr != nil {
					p.crisp, p.dir, p.lang = nil, "", ""
					return nil, nil, startErr
				}
				p.crisp = c
			}
			p.dir, p.lang = mdl.Dir, cfgLang
		}
		p.used++
		c := p.crisp
		return c, p.giveBack, nil
	}
	if p.crisp != nil {
		p.crisp.close()
		p.crisp, p.dir, p.lang = nil, "", ""
	}
	if libPath := p.effectiveLibPathLocked(); workerSupported.Load() && libPath != "" {
		if p.worker != nil && !p.worker.alive() {
			p.worker.close()
			p.worker, p.dir, p.lang = nil, "", ""
		}
		if p.worker == nil {
			w, err := startWorker()
			if err != nil {
				return nil, nil, err
			}
			p.worker = w
			p.dir, p.lang = "", ""
		}
		if p.dir != mdl.Dir || p.lang != cfgLang {
			if err := p.worker.loadModel(libPath, mdl, cfgLang, p.numThreads()); err != nil {
				if !p.worker.alive() {
					p.worker.close()
					p.worker, p.dir, p.lang = nil, "", ""
				}
				return nil, nil, err
			}
			p.dir, p.lang = mdl.Dir, cfgLang
		}
		p.used++
		w := p.worker
		return w, p.giveBack, nil
	}
	if p.rec != nil && (p.dir != mdl.Dir || p.lang != cfgLang) {
		p.rec.Destroy()
		p.rec, p.dir, p.lang = nil, "", ""
	}
	if p.rec == nil {
		rec, err := native.NewOfflineRecognizer(mdl, cfgLang, p.numThreads())
		if err != nil {
			return nil, nil, err
		}
		p.rec, p.dir, p.lang = rec, mdl.Dir, cfgLang
	}
	p.used++
	rec := p.rec
	return inProcessRecognizer{rec: rec}, p.giveBack, nil
}

// openVAD opens a Silero VAD instance inside the active worker (when worker
// mode is enabled) or in-process otherwise. Returns nil if vadPath is empty or
// cannot be loaded so callers fall back to loudness-based silence detection.
func (p *recognizers) openVAD(vadPath string) voiceDetector {
	if vadPath == "" {
		return nil
	}
	if workerSupported.Load() {
		p.mu.Lock()
		w, libPath := p.worker, p.effectiveLibPathLocked()
		p.mu.Unlock()
		if w != nil && w.alive() && libPath != "" {
			if v, err := w.openVAD(libPath, vadPath, 0.6, 2*liveWindow/16000.0, liveWindow/16000.0, liveWindow); err == nil {
				return v
			}
		}
		return nil
	}
	v, err := native.NewVAD(vadPath, 0.6, 2*liveWindow/16000.0, liveWindow/16000.0, liveWindow)
	if err != nil {
		return nil
	}
	return &inProcessVAD{vad: v, windowSize: liveWindow}
}

// workerPID reports the active worker or sidecar subprocess PID, or 0 when none is running.
func (p *recognizers) workerPID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.crisp != nil && p.crisp.alive() {
		return p.crisp.pid()
	}
	if p.worker == nil || !p.worker.alive() {
		return 0
	}
	return p.worker.pid()
}

// giveBack ends one borrow, and starts the clock that frees the model (and
// exits the worker or sidecar subprocess) when nothing has asked for it for a while.
func (p *recognizers) giveBack() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.used--
	if p.used <= 0 && (p.worker != nil || p.crisp != nil || p.rec != nil) && p.idle == nil {
		p.idle = time.AfterFunc(p.timeout(), p.freeIfIdle)
	}
}

func (p *recognizers) freeIfIdle() {
	p.mu.Lock()
	p.idle = nil
	if p.used > 0 {
		p.mu.Unlock()
		return
	}
	w, c, rec := p.worker, p.crisp, p.rec
	p.worker, p.crisp, p.rec, p.dir, p.lang = nil, nil, nil, "", ""
	p.mu.Unlock()
	if w != nil {
		w.close()
	}
	if c != nil {
		c.close()
	}
	if rec != nil {
		rec.Destroy()
	}
}

// release frees what the pool holds, terminating any worker or sidecar subprocess
// so all native memory is returned to the operating system immediately.
func (p *recognizers) release() {
	p.mu.Lock()
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	w, c, rec := p.worker, p.crisp, p.rec
	p.worker, p.crisp, p.rec, p.dir, p.lang = nil, nil, nil, "", ""
	p.mu.Unlock()
	if w != nil {
		w.close()
	}
	if c != nil {
		c.close()
	}
	if rec != nil {
		rec.Destroy()
	}
}
