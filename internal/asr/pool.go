package asr

import (
	"runtime"
	"sync"
	"time"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// asrThreads picks the ONNX Runtime intra-op thread count for this machine:
// enough cores to saturate matrix ops without oversubscribing and causing
// thread-pool contention (benchmarked on 12-core Apple Silicon where 8 threads
// beats both 2 and 12).
func asrThreads() int { return asrThreadsFor(runtime.NumCPU()) }

func asrThreadsFor(cpus int) int {
	return min(8, max(2, cpus*3/4))
}

// recognizerIdle is how long a loaded model is kept for the next job: long
// enough that a recording and the full pass over it share one load, short enough
// that an app left open does not keep a gigabyte for nothing.
const recognizerIdle = 2 * time.Minute

// recognizers keeps one loaded recognizer per model directory, so that a
// recording's live transcript and the full pass over the same file do not load
// the model twice. On a large model that is most of a gigabyte, and the two
// passes never overlap: the full one starts when the recording stops.
type recognizers struct {
	mu   sync.Mutex
	dir  string
	rec  *native.OfflineRecognizer
	used int
	idle *time.Timer
}

// borrow returns a recognizer for mdl, loading it when none is held for that
// directory, and a function that gives it back. A different model replaces the
// one held: a process that switches models is already paying for a load.
func (p *recognizers) borrow(mdl models.ASRModel) (*native.OfflineRecognizer, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	if p.rec != nil && p.dir != mdl.Dir {
		p.rec.Destroy()
		p.rec, p.dir = nil, ""
	}
	if p.rec == nil {
		rec, err := native.NewOfflineRecognizer(mdl, asrThreads())
		if err != nil {
			return nil, nil, err
		}
		p.rec, p.dir = rec, mdl.Dir
	}
	p.used++
	rec := p.rec
	return rec, p.giveBack, nil
}

// giveBack ends one borrow, and starts the clock that frees the model when
// nothing has asked for it for a while.
func (p *recognizers) giveBack() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.used--
	if p.used <= 0 && p.rec != nil && p.idle == nil {
		p.idle = time.AfterFunc(recognizerIdle, p.freeIfIdle)
	}
}

func (p *recognizers) freeIfIdle() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idle = nil
	if p.used <= 0 && p.rec != nil {
		p.rec.Destroy()
		p.rec, p.dir = nil, ""
	}
}

// release frees what the pool holds, whatever it is.
func (p *recognizers) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	if p.rec != nil {
		p.rec.Destroy()
		p.rec, p.dir = nil, ""
	}
}
