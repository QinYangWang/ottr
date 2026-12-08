package models

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Supported is one model Ottr can install by itself: where the archive or GGUF
// file comes from, what it must hash to, and the languages it hears.
type Supported struct {
	ID       string // the folder under the models directory
	Kind     string // the family inspectASRDir reports
	Engine   string // EngineCrispASR
	Name     string
	Detail   string // the languages, as the settings row writes them
	Size     int64  // the archive or GGUF file size in bytes
	URL      string
	SHA256   string
	FileName string // non-empty for single-file downloads (e.g. .gguf); empty for .tar.bz2 archives
}

// supported lists the model families Ottr accepts, with the pinned archive or
// GGUF file of each: a different release is a change to this table, not a
// runtime choice.
var supported = []Supported{
	{
		ID:       "crispasr-sensevoice-small-q4_k",
		Kind:     KindSenseVoice,
		Engine:   EngineCrispASR,
		Name:     "SenseVoice Small (CrispASR Q4_K)",
		Detail:   "zh · en · ja · ko · yue · low RAM",
		Size:     135553632,
		URL:      "https://huggingface.co/cstr/sensevoice-small-GGUF/resolve/main/sensevoice-small-q4_k.gguf",
		SHA256:   "8a41cfd32e6fd8f5ca330e2425e87bfbed128b42779b40dcc5d100040ec63cc9",
		FileName: "sensevoice-small-q4_k.gguf",
	},
	{
		ID:       "crispasr-sensevoice-small-q8_0",
		Kind:     KindSenseVoice,
		Engine:   EngineCrispASR,
		Name:     "SenseVoice Small (CrispASR Q8_0)",
		Detail:   "zh · en · ja · ko · yue · low RAM",
		Size:     251674976,
		URL:      "https://huggingface.co/cstr/sensevoice-small-GGUF/resolve/main/sensevoice-small-q8_0.gguf",
		SHA256:   "6b84003db9da214c129bcdbb1c471d25b211775a905aecb253dd23aebf18b7f4",
		FileName: "sensevoice-small-q8_0.gguf",
	},
	{
		ID:       "crispasr-cohere-transcribe-2-nano-q4_k",
		Kind:     KindCohereTranscribe2Nano,
		Engine:   EngineCrispASR,
		Name:     "Cohere Transcribe 2 Nano (Q4_K)",
		Detail:   "14 langs + auto · 10ms timestamps · 0.45B",
		Size:     283641920,
		URL:      "https://huggingface.co/cstr/cohere-transcribe-2.0-nano-GGUF/resolve/main/cohere-transcribe-2-nano-q4_k.gguf",
		SHA256:   "8371a9b6f043166d2775094de78bf070f949959abb5739be247c5300b8deb3b6",
		FileName: "cohere-transcribe-2-nano-q4_k.gguf",
	},
	{
		ID:       "crispasr-cohere-transcribe-2-nano-q8_0",
		Kind:     KindCohereTranscribe2Nano,
		Engine:   EngineCrispASR,
		Name:     "Cohere Transcribe 2 Nano (Q8_0)",
		Detail:   "14 langs + auto · 10ms timestamps · 0.45B · recommended",
		Size:     504498240,
		URL:      "https://huggingface.co/cstr/cohere-transcribe-2.0-nano-GGUF/resolve/main/cohere-transcribe-2-nano-q8_0.gguf",
		SHA256:   "190d17c4cc5eb57cea55d4b8dae41ec1c033c6f7e8a7bd1efcd526d0cc4e9037",
		FileName: "cohere-transcribe-2-nano-q8_0.gguf",
	},
	{
		ID:       "crispasr-cohere-transcribe-2-q4_k",
		Kind:     KindCohereTranscribe2,
		Engine:   EngineCrispASR,
		Name:     "Cohere Transcribe 2 (Q4_K)",
		Detail:   "14 langs + auto · 10ms timestamps · 2B",
		Size:     1251917792,
		URL:      "https://huggingface.co/cstr/cohere-transcribe-2.0-GGUF/resolve/main/cohere-transcribe-2-q4_k.gguf",
		SHA256:   "1d20179c4e6a1025b88be8b688e0fd3889064d81e78ba035c5dc9d1e1a722960",
		FileName: "cohere-transcribe-2-q4_k.gguf",
	},
	{
		ID:       "crispasr-cohere-transcribe-2-q8_0",
		Kind:     KindCohereTranscribe2,
		Engine:   EngineCrispASR,
		Name:     "Cohere Transcribe 2 (Q8_0)",
		Detail:   "14 langs + auto · 10ms timestamps · 2B · recommended",
		Size:     2313732064,
		URL:      "https://huggingface.co/cstr/cohere-transcribe-2.0-GGUF/resolve/main/cohere-transcribe-2-q8_0.gguf",
		SHA256:   "4f9e7fa9b5af1f4f993d6984f2218ffa38502a8578dc821f99aecefbea561820",
		FileName: "cohere-transcribe-2-q8_0.gguf",
	},
	{
		ID:       "crispasr-haas-ja-v1.0-q4_k",
		Kind:     KindHaasJA,
		Engine:   EngineCrispASR,
		Name:     "Haas-ja v1.0 (Q4_K)",
		Detail:   "ja · FastConformer + TDT",
		Size:     386398272,
		URL:      "https://huggingface.co/cstr/Haas-ja-v1.0-GGUF/resolve/main/haas-ja-v1.0-q4_k.gguf",
		SHA256:   "873bff08c312edcfc5651709d4a52ca8526cc7abedcf162b7f3f27f245db85fe",
		FileName: "haas-ja-v1.0-q4_k.gguf",
	},
	{
		ID:       "crispasr-haas-ja-v1.0-q8_0",
		Kind:     KindHaasJA,
		Engine:   EngineCrispASR,
		Name:     "Haas-ja v1.0 (Q8_0)",
		Detail:   "ja · FastConformer + TDT · recommended",
		Size:     656182656,
		URL:      "https://huggingface.co/cstr/Haas-ja-v1.0-GGUF/resolve/main/haas-ja-v1.0-q8_0.gguf",
		SHA256:   "630fb47ac99d5111b0f99a7488857405611f05d7acae0fb2ceba4847ae1f9a2c",
		FileName: "haas-ja-v1.0-q8_0.gguf",
	},
}

// SupportedModels are the models Ottr can run, downloaded or not.
func SupportedModels() []Supported {
	out := make([]Supported, len(supported))
	copy(out, supported)
	return out
}

// supportedByID is the pinned entry a model folder is named for.
func supportedByID(id string) (Supported, bool) {
	for _, s := range supported {
		if s.ID == id {
			return s, true
		}
	}
	return Supported{}, false
}

func normalizeEngine(engine string) string {
	if engine == "" {
		return EngineCrispASR
	}
	return engine
}

// ownerOf is the pinned entry a copy on disk belongs to: the one its folder is
// named for, else the first of its family and engine (a copy installed by hand).
func ownerOf(info Info) string {
	if s, ok := supportedByID(info.ID); ok && s.Kind == info.Kind && normalizeEngine(s.Engine) == normalizeEngine(info.Engine) {
		return s.ID
	}
	for _, s := range supported {
		if s.Kind == info.Kind && normalizeEngine(s.Engine) == normalizeEngine(info.Engine) {
			return s.ID
		}
	}
	return ""
}

// Offer is one supported model as the settings page shows it: the copy on
// disk when there is one, else what a download would fetch.
type Offer struct {
	ID           string
	Name         string
	Detail       string
	Kind         string
	Engine       string
	Path         string // where a usable copy lives, "" when none is
	Installed    bool
	SizeBytes    int64  // the copy's size on disk
	DownloadSize int64  // the archive's size when it is not installed
	Error        string // why the copy on disk cannot be used
}

// Available lists every supported model in catalog order: each copy on disk as
// its own offer under the entry it belongs to (ownerOf), and the size still to
// download for an entry with none.
func (m *Manager) Available() []Offer {
	list, _ := m.ListModels()
	byEntry := make(map[string][]Info, len(list))
	for _, info := range list {
		if info.Installed {
			owner := ownerOf(info)
			byEntry[owner] = append(byEntry[owner], info)
		}
	}
	selected := m.SelectedDir()
	var out []Offer
	for _, s := range supported {
		copies := byEntry[s.ID]
		if len(copies) == 0 {
			out = append(out, Offer{ID: s.ID, Name: s.Name, Detail: s.Detail, Kind: s.Kind, Engine: normalizeEngine(s.Engine), DownloadSize: s.Size})
			continue
		}
		// The chosen copy leads; the others follow, each usable on its own.
		pick := copies[0]
		for _, copy := range copies {
			if copy.Path == selected {
				pick = copy
			}
		}
		ordered := append([]Info{pick}, copies...)
		seen := make(map[string]bool, len(copies))
		for _, copy := range ordered {
			if seen[copy.Path] {
				continue
			}
			seen[copy.Path] = true
			out = append(out, Offer{
				ID: copy.ID, Name: s.Name, Detail: s.Detail, Kind: s.Kind, Engine: normalizeEngine(s.Engine),
				Path: copy.Path, Installed: true, SizeBytes: copy.SizeBytes,
			})
		}
	}
	return out
}

// InstallUnpacksAt is the fraction of an install's progress the archive
// arriving takes; the rest is checking it and unpacking it, which on the big
// models is a real piece of the wait.
const InstallUnpacksAt = 0.9

// Download installs one supported model from its pinned archive, reporting
// how far the whole install — fetching, checking and unpacking — has come as
// a fraction.
func (m *Manager) Download(ctx context.Context, id string, progress func(float64)) error {
	for _, s := range supported {
		if s.ID == id {
			return m.Install(ctx, s, progress)
		}
	}
	return fmt.Errorf("unknown model %q", id)
}

// Install fetches one archive, checks it against its SHA-256, and unpacks it
// into the models directory. A failed install leaves nothing behind.
func (m *Manager) Install(ctx context.Context, s Supported, progress func(float64)) error {
	dir := m.ModelsDir()
	if dir == "" {
		return errors.New("no models folder is configured")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, s.ID)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s is already installed", s.Name)
	}
	report := func(p float64) {
		if progress != nil {
			progress(p)
		}
	}

	singleFile := s.FileName != "" || strings.HasSuffix(strings.ToLower(s.URL), ".gguf")
	pattern := ".download-*.tar.bz2"
	if singleFile {
		pattern = ".download-*.gguf"
	}
	archive, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	hash := sha256.New()
	downloadShare := InstallUnpacksAt
	if singleFile {
		downloadShare = 0.98
	}
	var fetchErr error
	for _, candidate := range DownloadURLs(s.URL) {
		if err := archive.Truncate(0); err != nil {
			archive.Close()
			return err
		}
		if _, err := archive.Seek(0, io.SeekStart); err != nil {
			archive.Close()
			return err
		}
		hash.Reset()
		fetchErr = fetch(ctx, candidate, io.MultiWriter(archive, hash), s.Size, func(p float64) {
			report(p * downloadShare)
		})
		if fetchErr == nil || ctx.Err() != nil {
			break
		}
	}
	if fetchErr != nil {
		archive.Close()
		return fetchErr
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != s.SHA256 {
		return fmt.Errorf("%s: the archive hashes to %s, not %s", s.Name, got, s.SHA256)
	}

	stage, err := os.MkdirTemp(dir, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if singleFile {
		report(downloadShare)
		name := s.FileName
		if name == "" {
			name = filepath.Base(s.URL)
		}
		if err := os.Rename(archive.Name(), filepath.Join(stage, name)); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	} else {
		report(InstallUnpacksAt)
		err = extractTarBz2(archive.Name(), stage, func(p float64) {
			report(InstallUnpacksAt + (1-InstallUnpacksAt)*p)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	if _, err := inspectASRDir(stage); err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	if err := os.Rename(stage, target); err != nil {
		return err
	}
	report(1)
	return nil
}

// fetch copies a URL into w, calling progress with the fraction received.
func fetch(ctx context.Context, url string, w io.Writer, size int64, progress func(float64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := DownloadHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = size
	}
	var seen int64
	buf := make([]byte, 512<<10)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			seen += int64(n)
			if progress != nil && total > 0 {
				progress(min(float64(seen)/float64(total), 1))
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("download %s: %w", url, readErr)
		}
	}
}

// countReader reports how much of r has been read.
type countReader struct {
	r    io.Reader
	read *int64
}

func (c countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.read += int64(n)
	return n, err
}

// extractTarBz2 unpacks a model archive into dest, dropping the archive's own
// root folder so the files land where inspectASRDir looks for them, and
// reports how much of the archive it has worked through as a fraction.
func extractTarBz2(path, dest string, progress func(float64)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	var read int64
	in := countReader{bufio.NewReaderSize(f, 1<<20), &read}
	tr := tar.NewReader(bzip2.NewReader(in))
	buf := make([]byte, 1<<20)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if progress != nil && info.Size() > 0 {
			progress(min(float64(read)/float64(info.Size()), 1))
		}
		name := filepath.ToSlash(filepath.Clean(hdr.Name))
		if i := strings.IndexByte(name, '/'); i < 0 {
			continue
		} else {
			name = name[i+1:]
		}
		if name == "" || name == "." || strings.HasPrefix(name, "..") {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if !strings.HasPrefix(target, dest+string(os.PathSeparator)) {
			return fmt.Errorf("archive entry escapes the folder: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.Create(target)
			if err != nil {
				return err
			}
			if _, err := io.CopyBuffer(out, tr, buf); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}
