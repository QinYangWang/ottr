//go:build darwin

package ocr

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRecognizeOnDeviceText(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(255, 255, 255))).Children(func() {
			ui.Text("Hello OCR 2026").Style(s.FontSize(48), s.TextColor(s.RGB(0, 0, 0)))
		})
	}, 640, 160)
	tt.Frame()
	text, err := Recognize(tt.Image(), []string{"en-US", "zh-Hans"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(text), "hello") || !strings.Contains(text, "2026") {
		t.Fatalf("recognized %q, want Hello OCR 2026", text)
	}
}
