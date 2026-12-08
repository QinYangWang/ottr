package models

import (
	"reflect"
	"testing"
)

func TestDownloadURLs(t *testing.T) {
	hfURL := "https://huggingface.co/cstr/Haas-ja-v1.0-GGUF/resolve/main/haas-ja-v1.0-q8_0.gguf"
	mirrorURL := "https://hf-mirror.com/cstr/Haas-ja-v1.0-GGUF/resolve/main/haas-ja-v1.0-q8_0.gguf"

	t.Run("default falls back to hf-mirror", func(t *testing.T) {
		t.Setenv("HF_ENDPOINT", "")
		t.Setenv("OTTR_HF_MIRROR", "")
		got := DownloadURLs(hfURL)
		want := []string{hfURL, mirrorURL}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("DownloadURLs = %v, want %v", got, want)
		}
	})

	t.Run("HF_ENDPOINT tries mirror first", func(t *testing.T) {
		t.Setenv("HF_ENDPOINT", "https://hf-mirror.com/")
		t.Setenv("OTTR_HF_MIRROR", "")
		got := DownloadURLs(hfURL)
		want := []string{mirrorURL, hfURL}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("DownloadURLs = %v, want %v", got, want)
		}
	})

	t.Run("OTTR_HF_MIRROR=1 tries hf-mirror first", func(t *testing.T) {
		t.Setenv("HF_ENDPOINT", "")
		t.Setenv("OTTR_HF_MIRROR", "1")
		got := DownloadURLs(hfURL)
		want := []string{mirrorURL, hfURL}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("DownloadURLs = %v, want %v", got, want)
		}
	})

	t.Run("OTTR_GH_MIRROR proxies github release URLs", func(t *testing.T) {
		ghURL := "https://github.com/CrispStrobe/CrispASR/releases/download/v0.8.57/crispasr-macos-arm64.tar.gz"
		t.Setenv("OTTR_GH_MIRROR", "https://gh-proxy.com/")
		got := DownloadURLs(ghURL)
		want := []string{"https://gh-proxy.com/" + ghURL, ghURL}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("DownloadURLs = %v, want %v", got, want)
		}
	})

	t.Run("non-hf URL unchanged", func(t *testing.T) {
		u := "http://127.0.0.1:8080/model.gguf"
		got := DownloadURLs(u)
		want := []string{u}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("DownloadURLs = %v, want %v", got, want)
		}
	})
}
