package native

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"ottr/internal/ocr"
)

const (
	liveOCRTick    = 1500 * time.Millisecond
	liveOCRMaxText = 1200
)

// startLiveOCR reads text visible on screen at a gentle interval while a
// video recording runs, using the operating system's local OCR. The latest
// text becomes context for AI and local Qwen translation requests.
func (a *App) startLiveOCR() {
	a.stopLiveOCR()
	if a.Trans == nil || a.Preview == nil || a.sourceID == "" {
		return
	}
	if !a.Trans.GetSettings().ScreenOCR {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ocrCancel = cancel
	source, pv := a.sourceID, a.Preview
	go func() {
		ticker := time.NewTicker(liveOCRTick)
		defer ticker.Stop()
		for {
			if img, err := pv.CaptureSnapshot(ctx, source, 1280); err == nil && img != nil {
				if text, err := ocr.Recognize(img, ocrLanguages()); err == nil {
					if text = compactOCRText(text); text != "" {
						a.update(func() {
							if ctx.Err() == nil {
								a.liveOCR = text
							}
						})
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (a *App) stopLiveOCR() {
	if a.ocrCancel != nil {
		a.ocrCancel()
		a.ocrCancel = nil
	}
	a.liveOCR = ""
}

func ocrLanguages() []string {
	return []string{"zh-Hans", "zh-Hant", "ja-JP", "en-US", "ko-KR"}
}

// compactOCRText drops duplicate or blank lines and bounds the context sent
// to the model.
func compactOCRText(s string) string {
	seen := map[string]bool{}
	var out []string
	total := 0
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		if total+len(line)+1 > liveOCRMaxText {
			break
		}
		out = append(out, line)
		total += len(line) + 1
	}
	joined := strings.Join(out, "\n")
	if utf8.RuneCountInString(joined) > liveOCRMaxText {
		rs := []rune(joined)
		joined = string(rs[:liveOCRMaxText])
	}
	return joined
}
