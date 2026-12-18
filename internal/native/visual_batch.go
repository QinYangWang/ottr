package native

import "time"

// queueVisualUpdate batches background visual updates (thumbnails, row facts,
// audio devices and initial details) into one window remake at most every
// 130ms. MyGo's inspector warns when the root Dynamic is remade three times in
// a row within 250ms; a single startup would otherwise trigger that from each
// thumbnail and device load landing separately.
func (a *App) queueVisualUpdate(fn func()) {
	a.visualMu.Lock()
	a.visualFns = append(a.visualFns, fn)
	if a.visualTimer == nil {
		delay := 60 * time.Millisecond
		if !a.visualLast.IsZero() {
			if wait := 130*time.Millisecond - time.Since(a.visualLast); wait > delay {
				delay = wait
			}
		}
		a.visualTimer = time.AfterFunc(delay, a.flushVisualUpdates)
	}
	a.visualMu.Unlock()
}

func (a *App) flushVisualUpdates() {
	a.visualMu.Lock()
	fns := a.visualFns
	a.visualFns = nil
	a.visualTimer = nil
	if len(fns) > 0 {
		a.visualLast = time.Now()
	}
	a.visualMu.Unlock()
	if len(fns) == 0 {
		return
	}
	a.update(func() {
		for _, fn := range fns {
			fn()
		}
	})
}
