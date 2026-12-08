package asr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ottr/internal/models"
)

// Target is a GOOS/GOARCH pair CrispASR ships prebuilt binaries for.
type Target struct {
	OS   string
	Arch string
}

// String formats t as "os/arch" (the form -platform takes).
func (t Target) String() string { return t.OS + "/" + t.Arch }

// Dir is the directory name under resources/ (the form mygo build reads).
func (t Target) Dir() string { return t.OS + "-" + t.Arch }

// ParseTarget parses "os/arch" or "os-arch" into a Target.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	var osName, arch string
	if i := strings.IndexAny(s, "/-"); i > 0 {
		osName, arch = s[:i], s[i+1:]
	}
	if osName == "" || arch == "" {
		return Target{}, fmt.Errorf("invalid platform %q (want os/arch)", s)
	}
	return Target{OS: osName, Arch: arch}, nil
}

// Targets lists the platforms CurrentCrispASR ships binaries for, sorted.
func Targets() []Target {
	out := make([]Target, 0, len(CurrentCrispASR.Targets))
	for t := range CurrentCrispASR.Targets {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

type asset struct {
	name string
	sha  string
}

// CrispASRVersion is a pinned CrispASR release whose platform archives this
// package verifies by SHA-256.
type CrispASRVersion struct {
	Tag     string
	Targets map[Target]asset
}

// CurrentCrispASR is the pinned CrispASR release installed by cmd/setup.
var CurrentCrispASR = CrispASRVersion{
	Tag:     "v0.8.57",
	Targets: crispASRReleases["v0.8.57"],
}

var crispASRReleases = map[string]map[Target]asset{
	"v0.8.57": {
		{"darwin", "arm64"}:  {"crispasr-macos-arm64.tar.gz", "b66466005a270ed7b1a2cb43c98e8815d6de74fbe0e9f4b735dc7a102494e02a"},
		{"darwin", "amd64"}:  {"crispasr-macos-x86_64.tar.gz", "28702f6b1f13306506a534049d7ee792fabd0ee6bef3f0e90860af4d9dd28759"},
		{"windows", "amd64"}: {"crispasr-windows-x86_64-cpu.zip", "08beddf6eb2fed9e4c099211945e0ddb591c16b8825edee46b664a2b2d04807e"},
		{"linux", "amd64"}:   {"crispasr-linux-x86_64.tar.gz", "fbe7f34ce647eb0c76e020bc2295c37d17ae8f166a3a9f009c16877aaec838d4"},
		{"linux", "arm64"}:   {"crispasr-linux-arm64.tar.gz", "d4fd9a8e3dc8e3e7901ae8c456fe04681b4c2185f70285692902b7e22c31cb22"},
	},
}

// Pinned FireRed VAD GGUF model (~2.35 MB) used by CrispASR for both live
// silence finalization (--stream-json --vad) and offline silence skipping.
const (
	FireRedVADFile   = "firered-vad.gguf"
	FireRedVADSHA256 = "72d37db1a5d2a9db386d1452b3f54d13f97bea79710105fc65acd050ea7db600"
)

var fireRedVADURL = "https://huggingface.co/cstr/firered-vad-GGUF/resolve/main/" + FireRedVADFile

// CrispASRBinaryName returns the executable file name for target OS.
func CrispASRBinaryName(goos string) string {
	if goos == "windows" {
		return "crispasr.exe"
	}
	return "crispasr"
}

// CheckCrispASR reports whether the CrispASR executable is present in dir.
func CheckCrispASR(v CrispASRVersion, dir string, t Target) error {
	if _, ok := v.Targets[t]; !ok {
		return fmt.Errorf("crispasr %s has no build for %s", v.Tag, t)
	}
	bin := CrispASRBinaryName(t.OS)
	if st, err := os.Stat(filepath.Join(dir, bin)); err != nil || st.IsDir() || st.Size() == 0 {
		return fmt.Errorf("%s: %s missing from %s", t, bin, dir)
	}
	return nil
}

// CheckFireRedVAD reports whether the pinned FireRed VAD GGUF model is in dir.
func CheckFireRedVAD(dir string) error {
	p := filepath.Join(dir, FireRedVADFile)
	if st, err := os.Stat(p); err != nil || st.IsDir() || st.Size() == 0 {
		return fmt.Errorf("%s missing from %s", FireRedVADFile, dir)
	}
	return nil
}

// InstallCrispASR downloads the pinned CrispASR archive for t, checks its
// SHA-256, and extracts the crispasr executable (plus any bundled shared
// libraries it links against) into dir.
func InstallCrispASR(ctx context.Context, v CrispASRVersion, t Target, dir, cacheDir string, force bool, logf func(string, ...any)) error {
	a, ok := v.Targets[t]
	if !ok {
		return fmt.Errorf("crispasr %s has no build for %s", v.Tag, t)
	}
	if !force && CheckCrispASR(v, dir, t) == nil {
		logf("%s: crispasr already installed in %s", t, dir)
		return nil
	}
	archive, err := cachedCrispASR(ctx, v.Tag, a, cacheDir, logf)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	written, err := unpackCrispASR(archive, t, dir, force)
	if err != nil {
		return fmt.Errorf("install crispasr %s: %w", t, err)
	}
	logf("%s: crispasr (%d files) in %s", t, len(written), dir)
	return nil
}

// InstallFireRedVAD downloads the pinned FireRed VAD GGUF model, verifies its
// SHA-256, and places it in dir beside the crispasr binary.
func InstallFireRedVAD(ctx context.Context, dir, cacheDir string, force bool, logf func(string, ...any)) error {
	dst := filepath.Join(dir, FireRedVADFile)
	if !force {
		if ok, err := checksum(dst, FireRedVADSHA256); err == nil && ok {
			logf("%s: already installed in %s", FireRedVADFile, dir)
			return nil
		}
	}
	if cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
		cacheDir = filepath.Join(base, "ottr", "crispasr")
	}
	cached := filepath.Join(cacheDir, FireRedVADFile)
	if ok, err := checksum(cached, FireRedVADSHA256); err == nil && ok {
		logf("cached %s", FireRedVADFile)
	} else {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return err
		}
		logf("downloading %s", fireRedVADURL)
		if err := downloadChecked(ctx, fireRedVADURL, cached, FireRedVADSHA256); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.Open(cached)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := writeFileAtomic(dst, f, 0o644); err != nil {
		return err
	}
	logf("%s in %s", FireRedVADFile, dir)
	return nil
}

var crispASRReleaseBase = "https://github.com/CrispStrobe/CrispASR/releases/download"

func cachedCrispASR(ctx context.Context, tag string, a asset, cacheDir string, logf func(string, ...any)) (string, error) {
	if cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
		cacheDir = filepath.Join(base, "ottr", "crispasr")
	}
	path := filepath.Join(cacheDir, a.name)
	if ok, err := checksum(path, a.sha); err == nil && ok {
		logf("cached %s", a.name)
		return path, nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/%s/%s", crispASRReleaseBase, tag, a.name)
	logf("downloading %s", url)
	if err := downloadChecked(ctx, url, path, a.sha); err != nil {
		return "", err
	}
	return path, nil
}

func checksum(path, want string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == want, nil
}

func downloadChecked(ctx context.Context, rawURL, dst, wantSHA string) error {
	var lastErr error
	for _, url := range models.DownloadURLs(rawURL) {
		lastErr = downloadCheckedOnce(ctx, url, dst, wantSHA)
		if lastErr == nil || ctx.Err() != nil {
			return lastErr
		}
	}
	return lastErr
}

func downloadCheckedOnce(ctx context.Context, url, dst, wantSHA string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := models.DownloadHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		return fmt.Errorf("download %s: %w", url, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantSHA {
		return fmt.Errorf("%s does not match pinned SHA-256 (got %s)", filepath.Base(dst), got)
	}
	return os.Rename(f.Name(), dst)
}

func wantCrispASRFile(base string, t Target) bool {
	if base == CrispASRBinaryName(t.OS) {
		return true
	}
	switch t.OS {
	case "darwin":
		return strings.HasSuffix(base, ".dylib")
	case "windows":
		return strings.HasSuffix(strings.ToLower(base), ".dll")
	default:
		return strings.Contains(base, ".so")
	}
}

func unpackCrispASR(archive string, t Target, dir string, force bool) ([]string, error) {
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		return unpackCrispASRZip(archive, t, dir, force)
	}
	return unpackCrispASRTarGz(archive, t, dir, force)
}

func unpackCrispASRTarGz(archive string, t Target, dir string, force bool) ([]string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	var written []string
	bin := CrispASRBinaryName(t.OS)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if !wantCrispASRFile(base, t) {
			continue
		}
		dst := filepath.Join(dir, base)
		if !force {
			if st, err := os.Stat(dst); err == nil && !st.IsDir() && st.Size() > 0 {
				written = append(written, base)
				continue
			}
		}
		mode := os.FileMode(0o644)
		if base == bin {
			mode = 0o755
		}
		if err := writeFileAtomic(dst, tr, mode); err != nil {
			return nil, err
		}
		written = append(written, base)
	}
	if err := CheckCrispASR(CurrentCrispASR, dir, t); err != nil {
		return nil, fmt.Errorf("archive %s missing %s", filepath.Base(archive), bin)
	}
	return written, nil
}

func unpackCrispASRZip(archive string, t Target, dir string, force bool) ([]string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var written []string
	bin := CrispASRBinaryName(t.OS)
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(zf.Name)
		if !wantCrispASRFile(base, t) {
			continue
		}
		dst := filepath.Join(dir, base)
		if !force {
			if st, err := os.Stat(dst); err == nil && !st.IsDir() && st.Size() > 0 {
				written = append(written, base)
				continue
			}
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if base == bin {
			mode = 0o755
		}
		err = writeFileAtomic(dst, rc, mode)
		rc.Close()
		if err != nil {
			return nil, err
		}
		written = append(written, base)
	}
	if err := CheckCrispASR(CurrentCrispASR, dir, t); err != nil {
		return nil, fmt.Errorf("archive %s missing %s", filepath.Base(archive), bin)
	}
	return written, nil
}

func writeFileAtomic(dst string, r io.Reader, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".crispasr-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}
