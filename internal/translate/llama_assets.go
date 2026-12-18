package translate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ottr/internal/models"
)

// LocalModel is a pinned GGUF translation model that Ottr can download and run
// locally via llama-server.
type LocalModel struct {
	ID       string
	Name     string
	Detail   string
	Size     int64
	URL      string
	SHA256   string
	FileName string
}

// LocalModelOffer is one local translation model as the Settings UI shows it.
type LocalModelOffer struct {
	ID           string
	Name         string
	Detail       string
	LLM          bool
	Installed    bool
	Path         string
	SizeBytes    int64
	DownloadSize int64
}

var supportedLocalModels = []LocalModel{
	{
		ID:       "qwen3.5-2b-q4_k_m",
		Name:     "Qwen3.5 2B (Q4_K_M)",
		Detail:   "Local LLM · proofreading, translation + summaries · recommended",
		Size:     1280835840,
		URL:      "https://huggingface.co/unsloth/Qwen3.5-2B-GGUF/resolve/main/Qwen3.5-2B-Q4_K_M.gguf",
		SHA256:   "aaf42c8b7c3cab2bf3d69c355048d4a0ee9973d48f16c731c0520ee914699223",
		FileName: "Qwen3.5-2B-Q4_K_M.gguf",
	},
	{
		ID:       "qwen3.5-0.8b-q4_k_m",
		Name:     "Qwen3.5 0.8B (Q4_K_M)",
		Detail:   "Local LLM · ultra light · translation + summaries",
		Size:     532517120,
		URL:      "https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF/resolve/main/Qwen3.5-0.8B-Q4_K_M.gguf",
		SHA256:   "bd258782e35f7f458f8aced1adc053e6e92e89bc735ba3be89d38a06121dc517",
		FileName: "Qwen3.5-0.8B-Q4_K_M.gguf",
	},
	{
		ID:       "qwen3.5-4b-q4_k_m",
		Name:     "Qwen3.5 4B (Q4_K_M)",
		Detail:   "Local LLM · translation + summaries · higher quality",
		Size:     2740937888,
		URL:      "https://huggingface.co/unsloth/Qwen3.5-4B-GGUF/resolve/main/Qwen3.5-4B-Q4_K_M.gguf",
		SHA256:   "00fe7986ff5f6b463e62455821146049db6f9313603938a70800d1fb69ef11a4",
		FileName: "Qwen3.5-4B-Q4_K_M.gguf",
	},
	{
		ID:       "qwen3-4b-q4_k_m",
		Name:     "Qwen3 4B (Q4_K_M)",
		Detail:   "Local LLM · proofreading, translation + summaries",
		Size:     2497280256,
		URL:      "https://huggingface.co/Qwen/Qwen3-4B-GGUF/resolve/main/Qwen3-4B-Q4_K_M.gguf",
		SHA256:   "7485fe6f11af29433bc51cab58009521f205840f5b4ae3a32fa7f92e8534fdf5",
		FileName: "Qwen3-4B-Q4_K_M.gguf",
	},
	{
		ID:       "qwen3-8b-q4_k_m",
		Name:     "Qwen3 8B (Q4_K_M)",
		Detail:   "Local LLM · translation + summaries · higher quality",
		Size:     5027783488,
		URL:      "https://huggingface.co/Qwen/Qwen3-8B-GGUF/resolve/main/Qwen3-8B-Q4_K_M.gguf",
		SHA256:   "d98cdcbd03e17ce47681435b5150e34c1417f50b5c0019dd560e4882c5745785",
		FileName: "Qwen3-8B-Q4_K_M.gguf",
	},
	{
		ID:       "hy-mt3-1.8b-q4_k_m",
		Name:     "HY-MT3 1.8B (Q4_K_M)",
		Detail:   "102 langs · fast local · translation only",
		Size:     1348432160,
		URL:      "https://huggingface.co/tencent/Hy-MT3-1.8B-GGUF/resolve/main/Hy-MT3-1.8B-Q4_K_M.gguf",
		SHA256:   "bae6e591103654ff43ef0de7d1492f6e6df1f955505f6bb2cc52e86fc399a942",
		FileName: "Hy-MT3-1.8B-Q4_K_M.gguf",
	},
	{
		ID:       "hy-mt3-1.8b-q8_0",
		Name:     "HY-MT3 1.8B (Q8_0)",
		Detail:   "102 langs · translation only · higher quality",
		Size:     1908528448,
		URL:      "https://huggingface.co/tencent/Hy-MT3-1.8B-GGUF/resolve/main/Hy-MT3-1.8B-Q8_0.gguf",
		SHA256:   "03e246991a57d31fe01ac203331e032eabd327ffd0098e570411b811f6119af8",
		FileName: "Hy-MT3-1.8B-Q8_0.gguf",
	},
	{
		ID:       "index-translate-2b-q4_k_m",
		Name:     "Index-Translate 2B (Q4_K_M)",
		Detail:   "150 langs · fast local · translation only",
		Size:     1310000000,
		URL:      "https://huggingface.co/IndexTeam/Index-Translate-2B-GGUF/resolve/main/Index-Translate-2B.Q4_K_M.gguf",
		SHA256:   "044b313d29342bd3b2c77cbb64023ca0d209bd9b3247763f9d162767ef2d746a",
		FileName: "Index-Translate-2B.Q4_K_M.gguf",
	},
	{
		ID:       "index-translate-2b-q8_0",
		Name:     "Index-Translate 2B (Q8_0)",
		Detail:   "150 langs · translation only · higher quality",
		Size:     2080000000,
		URL:      "https://huggingface.co/IndexTeam/Index-Translate-2B-GGUF/resolve/main/Index-Translate-2B.Q8_0.gguf",
		SHA256:   "a09d287f41d297206947a2e51acc29dd03c8b22356111fdb1e289c0c97c173f3",
		FileName: "Index-Translate-2B.Q8_0.gguf",
	},
}

// SupportedLocalModels returns the pinned GGUF translation models Ottr offers.
func SupportedLocalModels() []LocalModel {
	out := make([]LocalModel, len(supportedLocalModels))
	copy(out, supportedLocalModels)
	return out
}

// isLocalLLM reports whether the local GGUF is a general Qwen LLM that takes
// prompts, proofreading and summaries, rather than a dedicated translation-only
// model.
func isLocalLLM(id string) bool { return strings.HasPrefix(id, "qwen3") }

// IsLocalLLM reports whether the local model ID is a general Qwen LLM.
func IsLocalLLM(id string) bool { return isLocalLLM(id) }

func localModelByID(id string) (LocalModel, bool) {
	for _, m := range supportedLocalModels {
		if m.ID == id {
			return m, true
		}
	}
	return LocalModel{}, false
}

// Pinned ggml-org/llama.cpp release (published 2026-11-30) with verified
// SHA-256 digests per platform.
const llamaReleaseTag = "b12856"

type llamaAsset struct {
	name string
	sha  string
}

var llamaReleaseAssets = map[string]llamaAsset{
	"darwin/arm64":      {"llama-b12856-bin-macos-arm64.tar.gz", "3ffb2d54d2938ef35bbd037ffa76c170b84eae8cb9a797804a919857a4427530"},
	"darwin/amd64":      {"llama-b12856-bin-macos-x64.tar.gz", "d1eb1fcd197be9389f7c0ca7fc704ee0f141b13e05956d971f028d8290c06edf"},
	"windows/amd64/vk":  {"llama-b12856-bin-win-vulkan-x64.zip", "63a2fce063165f095d9a4d964c8c49baa344e0eeadca3890f35bb58efde0d169"},
	"windows/amd64/cpu": {"llama-b12856-bin-win-cpu-x64.zip", "82e238c1170fb6778950abea3b7c7e4813de17e19d9e86a079272060e621af37"},
	"linux/amd64":       {"llama-b12856-bin-ubuntu-x64.tar.gz", "1871ed6100f5c67e2fee3e5a6949085f28059a1b559cf262bc7f7e0adb2d62fa"},
	"linux/arm64":       {"llama-b12856-bin-ubuntu-arm64.tar.gz", "f8dd8b5798eafc1a9b3fa830b6f373f44018c50b745de890820162b0a459a726"},
}

// LlamaServerBinaryName returns the llama-server executable name for goos.
func LlamaServerBinaryName(goos string) string {
	if goos == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func hasWindowsVulkan() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	st, err := os.Stat(filepath.Join(root, "System32", "vulkan-1.dll"))
	return err == nil && !st.IsDir()
}

func llamaAssetFor(goos, goarch string) (llamaAsset, error) {
	if goos == "windows" && goarch == "amd64" {
		if hasWindowsVulkan() && os.Getenv("OTTR_LLAMA_CPU") != "1" {
			return llamaReleaseAssets["windows/amd64/vk"], nil
		}
		return llamaReleaseAssets["windows/amd64/cpu"], nil
	}
	a, ok := llamaReleaseAssets[goos+"/"+goarch]
	if !ok {
		return llamaAsset{}, fmt.Errorf("llama-server %s has no prebuilt archive for %s/%s", llamaReleaseTag, goos, goarch)
	}
	return a, nil
}

// FindLlamaServer locates an existing llama-server executable: OTTR_LLAMA_SERVER,
// <binDir>/llama/, next to the Ottr executable, or PATH.
func FindLlamaServer(binDir string) string {
	if env := strings.TrimSpace(os.Getenv("OTTR_LLAMA_SERVER")); env != "" {
		if st, err := os.Stat(env); err == nil && !st.IsDir() {
			return env
		}
	}
	name := LlamaServerBinaryName(runtime.GOOS)
	candidates := []string{}
	if binDir != "" {
		candidates = append(candidates,
			filepath.Join(binDir, "llama", name),
			filepath.Join(binDir, name),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "bin", "llama", name),
			filepath.Join(exeDir, name),
		)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// EnsureLlamaServer returns an installed llama-server path, downloading and
// extracting the pinned release into <binDir>/llama if not yet present.
func EnsureLlamaServer(ctx context.Context, binDir string, progress func(float64)) (string, error) {
	if existing := FindLlamaServer(binDir); existing != "" {
		return existing, nil
	}
	if binDir == "" {
		return "", errors.New("llama-server bin directory is not configured")
	}
	asset, err := llamaAssetFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	llamaDir := filepath.Join(binDir, "llama")
	if err := os.MkdirAll(llamaDir, 0o755); err != nil {
		return "", err
	}
	rawURL := fmt.Sprintf("https://github.com/ggml-org/llama.cpp/releases/download/%s/%s", llamaReleaseTag, asset.name)
	tmpArchive := filepath.Join(llamaDir, ".download-"+asset.name)
	defer os.Remove(tmpArchive)
	if err := downloadVerified(ctx, rawURL, asset.sha, tmpArchive, 0, progress); err != nil {
		return "", fmt.Errorf("download llama-server: %w", err)
	}
	if err := unpackLlamaArchive(tmpArchive, llamaDir, runtime.GOOS); err != nil {
		return "", fmt.Errorf("unpack llama-server: %w", err)
	}
	binPath := filepath.Join(llamaDir, LlamaServerBinaryName(runtime.GOOS))
	if st, err := os.Stat(binPath); err != nil || st.IsDir() || st.Size() == 0 {
		return "", fmt.Errorf("llama-server binary missing after unpack in %s", llamaDir)
	}
	return binPath, nil
}

func wantLlamaArchiveFile(base, goos string) bool {
	lower := strings.ToLower(base)
	if lower == strings.ToLower(LlamaServerBinaryName(goos)) {
		return true
	}
	switch goos {
	case "windows":
		return strings.HasSuffix(lower, ".dll")
	case "darwin":
		return strings.HasSuffix(lower, ".dylib") || strings.HasSuffix(lower, ".metal") || strings.HasSuffix(lower, ".metallib")
	default:
		return strings.HasSuffix(lower, ".so") || strings.Contains(lower, ".so.")
	}
}

func unpackLlamaArchive(archivePath, dstDir, goos string) error {
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			base := filepath.Base(f.Name)
			if !wantLlamaArchiveFile(base, goos) {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = writeExtractedFile(filepath.Join(dstDir, base), rc, f.Mode())
			_ = rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		base := filepath.Base(hdr.Name)
		if !wantLlamaArchiveFile(base, goos) {
			continue
		}
		dst := filepath.Join(dstDir, base)
		switch hdr.Typeflag {
		case tar.TypeReg:
			if err := writeExtractedFile(dst, tr, os.FileMode(hdr.Mode)); err != nil {
				return err
			}
		case tar.TypeSymlink:
			_ = os.Remove(dst)
			if err := os.Symlink(filepath.Base(hdr.Linkname), dst); err != nil {
				return err
			}
		}
	}
}

func writeExtractedFile(dst string, r io.Reader, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o755
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// AvailableLocalModels lists all pinned local GGUF translation models and
// whether each is installed on disk in modelsDir.
func AvailableLocalModels(modelsDir string) []LocalModelOffer {
	offers := make([]LocalModelOffer, 0, len(supportedLocalModels))
	for _, m := range supportedLocalModels {
		offer := LocalModelOffer{
			ID:           m.ID,
			Name:         m.Name,
			Detail:       m.Detail,
			LLM:          isLocalLLM(m.ID),
			DownloadSize: m.Size,
		}
		if modelsDir != "" {
			p := filepath.Join(modelsDir, m.ID, m.FileName)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
				offer.Installed = true
				offer.Path = p
				offer.SizeBytes = st.Size()
			}
		}
		offers = append(offers, offer)
	}
	return offers
}

// DownloadLocalModel installs llama-server (if missing) and downloads the
// pinned GGUF translation model into modelsDir with SHA-256 verification.
func DownloadLocalModel(ctx context.Context, binDir, modelsDir, modelID string, progress func(float64)) error {
	m, ok := localModelByID(modelID)
	if !ok {
		return fmt.Errorf("unknown local translation model %q", modelID)
	}
	if modelsDir == "" {
		return errors.New("local translation models directory is not configured")
	}
	report := func(p float64) {
		if progress != nil {
			progress(min(max(p, 0), 1))
		}
	}

	modelStart := 0.0
	if FindLlamaServer(binDir) == "" {
		modelStart = 0.15
		if _, err := EnsureLlamaServer(ctx, binDir, func(p float64) {
			report(p * modelStart)
		}); err != nil {
			return err
		}
	}

	dir := filepath.Join(modelsDir, m.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, m.FileName)
	tmp := dst + ".download"
	defer os.Remove(tmp)

	if err := downloadVerified(ctx, m.URL, m.SHA256, tmp, m.Size, func(p float64) {
		report(modelStart + p*(1-modelStart))
	}); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	report(1)
	return nil
}

// DeleteLocalModel removes an installed local translation model directory.
func DeleteLocalModel(modelsDir, modelID string) error {
	if _, ok := localModelByID(modelID); !ok {
		return fmt.Errorf("unknown local translation model %q", modelID)
	}
	if modelsDir == "" {
		return errors.New("local translation models directory is not configured")
	}
	return os.RemoveAll(filepath.Join(modelsDir, modelID))
}

func downloadVerified(ctx context.Context, rawURL, wantSHA, dstPath string, expectedSize int64, progress func(float64)) error {
	urls := models.DownloadURLs(rawURL)
	client := models.DownloadHTTPClient()
	var lastErr error
	for _, u := range urls {
		err := downloadOne(ctx, client, u, wantSHA, dstPath, expectedSize, progress)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = err
	}
	return lastErr
}

func downloadOne(ctx context.Context, client *http.Client, u, wantSHA, dstPath string, expectedSize int64, progress func(float64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %s", u, resp.Status)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	f, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	var written int64
	buf := make([]byte, 128<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return werr
			}
			_, _ = h.Write(buf[:n])
			written += int64(n)
			if progress != nil && total > 0 {
				progress(float64(written) / float64(total))
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			_ = f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if wantSHA != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, wantSHA) {
			return fmt.Errorf("sha256 mismatch for %s: got %s, want %s", filepath.Base(dstPath), got, wantSHA)
		}
	}
	return nil
}
