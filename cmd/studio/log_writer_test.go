package main

import (
	"bytes"
	"strings"
	"testing"

	"ottr/internal/native"
)

func TestContextLogWriterAnnotatesMyGoWarnings(t *testing.T) {
	native.SetLogContext(func() string { return `view=library last_control="Grid view" recent=[x]` })
	t.Cleanup(func() { native.SetLogContext(nil) })
	var buf bytes.Buffer
	w := contextLogWriter{dst: &buf}
	line := "2026/12/18 14:20:20 mygo: A Dynamic or DynamicOn at changed.go:82 made its elements anew 3 times\n"
	n, err := w.Write([]byte(line))
	if err != nil || n != len(line) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	got := buf.String()
	if !strings.Contains(got, `| ottr: view=library last_control="Grid view"`) {
		t.Fatalf("warning was not annotated: %q", got)
	}
	buf.Reset()
	plain := "2026/12/18 14:20:20 ordinary log line\n"
	if _, err := w.Write([]byte(plain)); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != plain {
		t.Fatalf("ordinary log changed: %q", got)
	}
}
