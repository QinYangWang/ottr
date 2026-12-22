package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ottr/internal/asr"
	"ottr/internal/models"
)

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

// The SHA-256 values are from the Hugging Face file pages (not the Xet hashes).
var archiveHashes = map[string]string{
	"cmn_hans_cn.tar.gz": "09d19ad18f5d7e91076880807e866cd16abd924c7052b55f71cdae91714fc166",
	"ja_jp.tar.gz":       "5de465fa7aaafc4e2c13aba44771550b8cd2dd29bb9b265daeb6d92ca8e0c136",
	"en_us.tar.gz":       "d9c2e37b41aacd41bc283554a0a82b5476b36887049774ecb2819dcaaa55a356",
}

// Text and W3C inputs use a first-download checksum. Models are pinned by Ottr.
func cached(ctx context.Context, path, url string) error {
	want := archiveHashes[filepath.Base(path)]
	if stamp, err := os.ReadFile(path + ".sha256"); err == nil {
		sum, err := digest(path)
		if err != nil {
			return err
		}
		if (want != "" && want != sum) || string(stamp) != sum+"  "+url+"\n" {
			return fmt.Errorf("cache mismatch: %s", path)
		}
		return nil
	}
	fmt.Println("GET", url)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: time.Hour}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		return fmt.Errorf("%s: unexpected response %s", url, resp.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".part-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	const capBytes = 2 << 30
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, capBytes+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 || n > capBytes {
		return fmt.Errorf("unexpected size %d for %s", n, url)
	}
	if want != "" && fmt.Sprintf("%x", h.Sum(nil)) != want {
		return fmt.Errorf("archive checksum mismatch: %s", url)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return os.WriteFile(path+".sha256", []byte(fmt.Sprintf("%x  %s\n", h.Sum(nil), url)), 0600)
}

func extractFleurs(dir, archive, tsv string, count int) error {
	rows, err := os.ReadFile(tsv)
	if err != nil {
		return err
	}
	want := map[string]string{}
	for _, row := range strings.Split(string(rows), "\n") {
		cols := strings.Split(row, "\t")
		if len(cols) < 3 || !strings.HasSuffix(cols[1], ".wav") || filepath.Base(cols[1]) != cols[1] || !filepath.IsLocal(cols[1]) {
			continue
		}
		if ref := strings.TrimSpace(cols[2]); ref != "" {
			want[cols[1]] = ref
		}
		if len(want) == count {
			break
		}
	}
	if len(want) != count {
		return fmt.Errorf("requested %d clips but only %d valid TSV rows", count, len(want))
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	tr := tar.NewReader(z)
	for len(want) > 0 {
		h, err := tr.Next()
		if err != nil {
			return fmt.Errorf("extracting %d pending clips: %w", len(want), err)
		}
		name := filepath.Base(h.Name)
		ref, ok := want[name]
		if !ok || !h.FileInfo().Mode().IsRegular() {
			continue
		}
		if h.Size <= 44 || h.Size > 32<<20 {
			return fmt.Errorf("invalid clip size: %s", name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
			return fmt.Errorf("invalid WAV: %s", name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, strings.TrimSuffix(name, ".wav")+".txt"), []byte(ref), 0600); err != nil {
			return err
		}
		delete(want, name)
	}
	_, err = io.Copy(io.Discard, z) // validate gzip trailer
	return err
}

func prepare(ctx context.Context, o options) error {
	if o.count < 1 {
		return fmt.Errorf("--count must be positive")
	}
	cache := filepath.Join(o.root, "cache")
	if o.assets {
		t := asr.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
		logf := func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
		if err := asr.InstallCrispASR(ctx, asr.CurrentCrispASR, t, o.bin, cache, false, logf); err != nil {
			return err
		}
		if err := asr.InstallFireRedVAD(ctx, o.bin, cache, false, logf); err != nil {
			return err
		}
		manager := models.NewManager(o.models, o.bin)
		for _, id := range strings.Split(o.ids, ",") {
			found := false
			for _, m := range models.SupportedModels() {
				if m.ID != modelID(id) {
					continue
				}
				found = true
				path := filepath.Join(o.models, m.ID, m.FileName)
				if _, err := os.Stat(path); os.IsNotExist(err) {
					fmt.Println("Installing", m.Name)
					if err := manager.Download(ctx, m.ID, nil); err != nil {
						return err
					}
				}
				if sum, err := digest(path); err != nil || sum != m.SHA256 {
					return fmt.Errorf("model checksum failed: %s", path)
				}
			}
			if !found {
				return fmt.Errorf("prepare requires explicit model IDs, unknown %q", id)
			}
		}
	}
	if err := os.MkdirAll(o.data, 0700); err != nil {
		return err
	}
	for _, set := range strings.Split(o.sets, ",") {
		switch set {
		case "none":
			continue
		case "w3c":
			for _, name := range []string{"voice-recognition", "video-captions", "clear-layout-design"} {
				for _, ext := range []string{".mp4", ".srt"} {
					file := name + ext
					if err := cached(ctx, filepath.Join(o.data, "en", "w3c", file), "https://media.w3.org/wai/perspective-videos/"+file); err != nil {
						return err
					}
				}
			}
		case "zh", "ja", "en":
			locale := map[string]string{"zh": "cmn_hans_cn", "ja": "ja_jp", "en": "en_us"}[set]
			url := "https://huggingface.co/datasets/google/fleurs/resolve/main/data/" + locale + "/"
			tsv := filepath.Join(cache, locale+".tsv")
			archive := filepath.Join(cache, locale+".tar.gz")
			if err := cached(ctx, tsv, url+"test.tsv"); err != nil {
				return err
			}
			if err := cached(ctx, archive, url+"audio/test.tar.gz"); err != nil {
				return err
			}
			parent := filepath.Join(o.data, set)
			dst := filepath.Join(parent, "fleurs")
			refHash, err := digest(tsv)
			if err != nil {
				return err
			}
			stamp := fmt.Sprintf("%s %s %d", archiveHashes[filepath.Base(archive)], refHash, o.count)
			if saved, err := os.ReadFile(filepath.Join(dst, ".source")); err == nil && string(saved) == stamp {
				continue
			}
			if err := os.MkdirAll(parent, 0700); err != nil {
				return err
			}
			dir, err := os.MkdirTemp(cache, "extract-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if err := extractFleurs(dir, archive, tsv, o.count); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, ".source"), []byte(stamp), 0600); err != nil {
				return err
			}
			if _, err := os.Stat(dst); err == nil {
				old := filepath.Join(cache, "previous-"+filepath.Base(dir))
				if err := os.Rename(dst, old); err != nil {
					return err
				}
				if err := os.Rename(dir, dst); err != nil {
					_ = os.Rename(old, dst)
					return err
				}
				fmt.Println("Previous subset retained at", old)
			} else if err := os.Rename(dir, dst); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown set %q", set)
		}
	}
	fmt.Println("Data:", o.data)
	return nil
}
