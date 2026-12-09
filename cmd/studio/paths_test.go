package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultRecordingsDir(t *testing.T) {
	userData := t.TempDir()
	videos := t.TempDir()

	// Fresh install uses <Videos>/Ottr.
	got := defaultRecordingsDir(userData, videos)
	want := filepath.Join(videos, "Ottr")
	if got != want {
		t.Fatalf("fresh install recordings dir = %q, want %q", got, want)
	}

	// Falls back to userData/recordings when videosDir is empty.
	if got := defaultRecordingsDir(userData, ""); got != filepath.Join(userData, "recordings") {
		t.Fatalf("empty videosDir = %q, want legacy fallback", got)
	}

	// Existing recordings in legacy userData/recordings are preserved.
	legacy := filepath.Join(userData, "recordings")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "clip.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := defaultRecordingsDir(userData, videos); got != legacy {
		t.Fatalf("existing legacy recordings dir = %q, want %q", got, legacy)
	}
}

func TestDefaultModelsDir(t *testing.T) {
	userData := t.TempDir()
	cache := t.TempDir()

	// macOS keeps userData/models (persistent across cache cleanups).
	if got := defaultModelsDir("darwin", userData, cache, "models"); got != filepath.Join(userData, "models") {
		t.Fatalf("darwin models dir = %q, want userData/models", got)
	}

	// Windows fresh install uses cache/models (local cache instead of roaming).
	if got := defaultModelsDir("windows", userData, cache, "models"); got != filepath.Join(cache, "models") {
		t.Fatalf("windows fresh models dir = %q, want cache/models", got)
	}

	// Windows preserves legacy userData/models when models already exist there.
	legacy := filepath.Join(userData, "models")
	if err := os.MkdirAll(filepath.Join(legacy, "sensevoice"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := defaultModelsDir("windows", userData, cache, "models"); got != legacy {
		t.Fatalf("windows legacy models dir = %q, want %q", got, legacy)
	}
}
