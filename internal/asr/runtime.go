package asr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// libraryNames are the files the native runtime is looked for, best first. The
// pinned build is what docs/models.md describes; another version with the same
// entry points loads, and the version it reports is shown in Settings.
var libraryNames = func() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"sherpa-onnx-c-api.dll"}
	case "darwin":
		return []string{"libsherpa-onnx-c-api.dylib"}
	default:
		return []string{"libsherpa-onnx-c-api.so"}
	}
}()

// Runtime is the state of the local ASR engines (sherpa-onnx and/or CrispASR).
type Runtime struct {
	Path            string `json:"path,omitempty"`            // sherpa-onnx library that loaded
	Version         string `json:"version,omitempty"`         // sherpa-onnx version, e.g. "2.0.1"
	CrispASRPath    string `json:"crispasrPath,omitempty"`    // crispasr sidecar executable path
	CrispASRVersion string `json:"crispasrVersion,omitempty"` // crispasr version, e.g. "0.8.57"
	Err             string `json:"err,omitempty"`             // why no ASR runtime is available
}

// OK reports whether at least one local ASR engine can run.
func (r Runtime) OK() bool { return r.Err == "" && (r.Path != "" || r.CrispASRPath != "") }

// RuntimeStatus verifies the local ASR runtimes (sherpa-onnx and CrispASR
// sidecar) and reports what is available. When worker mode is enabled, the
// sherpa-onnx probe runs in a short-lived worker subprocess so the parent
// process never maps libonnxruntime, and results are cached by path.
func (s *Service) RuntimeStatus() Runtime {
	crispPath, crispVer, crispErr := s.probeCrispASR()
	sherpaPath, sherpaVer, sherpaErr := s.probeSherpa()

	if crispPath != "" {
		s.setCrispASRPath(crispPath)
	}
	if sherpaPath != "" {
		s.setLibPath(sherpaPath)
	}
	if sherpaPath != "" || crispPath != "" {
		return Runtime{
			Path:            sherpaPath,
			Version:         sherpaVer,
			CrispASRPath:    crispPath,
			CrispASRVersion: crispVer,
		}
	}
	if sherpaErr != "" {
		return Runtime{Err: sherpaErr}
	}
	return Runtime{Err: crispErr}
}

func (s *Service) probeCrispASR() (path, version, errMsg string) {
	paths, dir := s.crispASRCandidates()
	if len(paths) == 0 {
		return "", "", fmt.Sprintf("crispasr binary is not in %s: put %s there", dir, CrispASRBinaryName(runtime.GOOS))
	}
	s.rtMu.Lock()
	cached := s.rtCache
	s.rtMu.Unlock()
	if cached.CrispASRPath != "" {
		for _, p := range paths {
			if p == cached.CrispASRPath {
				return cached.CrispASRPath, cached.CrispASRVersion, ""
			}
		}
	}
	var lastErr string
	for _, p := range paths {
		v, err := probeCrispASRVersion(p)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		s.rtMu.Lock()
		s.rtCache.CrispASRPath = p
		s.rtCache.CrispASRVersion = v
		s.rtMu.Unlock()
		return p, v, ""
	}
	return "", "", lastErr
}

func (s *Service) probeSherpa() (path, version, errMsg string) {
	if !native.Available {
		return "", "", native.ErrUnavailable.Error()
	}
	paths, dir := s.libraryCandidates()
	if len(paths) == 0 {
		return "", "", fmt.Sprintf("the sherpa-onnx library is not in %s: put %s there with onnxruntime beside it",
			dir, strings.Join(libraryNames, " / "))
	}
	if workerSupported.Load() {
		s.rtMu.Lock()
		cached := s.rtCache
		s.rtMu.Unlock()
		if cached.Path != "" {
			for _, p := range paths {
				if p == cached.Path {
					setDefaultWorkerLib(cached.Path)
					return cached.Path, cached.Version, ""
				}
			}
		}
		w, err := startWorker()
		if err != nil {
			return "", "", err.Error()
		}
		defer w.close()
		var lastErr string
		for _, p := range paths {
			v, err := w.loadLib(p)
			if err != nil {
				lastErr = err.Error()
				continue
			}
			if v == "" {
				v = "unknown version"
			}
			s.rtMu.Lock()
			s.rtCache.Path = p
			s.rtCache.Version = v
			s.rtMu.Unlock()
			setDefaultWorkerLib(p)
			return p, v, ""
		}
		return "", "", lastErr
	}
	var lastErr string
	for _, p := range paths {
		v, err := native.Load(p)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if v == "" {
			v = "unknown version"
		}
		return p, v, ""
	}
	return "", "", lastErr
}

// ready fails with the runtime's own error when no local ASR engine can run.
func (s *Service) ready() error {
	_, err := s.readyLib()
	return err
}

func (s *Service) readyLib() (string, error) {
	rt := s.RuntimeStatus()
	if !rt.OK() {
		return "", errors.New(rt.Err)
	}
	return rt.Path, nil
}

// readyFor verifies that the runtime required by mdl (CrispASR sidecar for
// GGUF models, sherpa-onnx for ONNX models) is installed and usable.
func (s *Service) readyFor(mdl models.ASRModel) (string, error) {
	rt := s.RuntimeStatus()
	if mdl.IsCrispASR() {
		if rt.CrispASRPath == "" {
			_, _, errMsg := s.probeCrispASR()
			return "", errors.New(errMsg)
		}
		return rt.Path, nil
	}
	if rt.Path == "" {
		_, _, errMsg := s.probeSherpa()
		return "", errors.New(errMsg)
	}
	return rt.Path, nil
}

func (s *Service) crispASRCandidates() ([]string, string) {
	dirs := s.binDirs()
	bin := CrispASRBinaryName(runtime.GOOS)
	var paths []string
	for _, dir := range dirs {
		p := filepath.Join(dir, bin)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			paths = append(paths, p)
		}
	}
	if len(dirs) == 0 {
		return nil, "<userData>/bin"
	}
	return paths, strings.Join(dirs, " or ")
}

// libraryCandidates lists the library files to try, and the directory they are
// expected in.
//
// The app's own resources come first: an install carries the library with it.
// The configured bin directory comes next, which is where a user who installed
// it by hand puts it and what `go run` uses. Nothing on PATH is tried: a library
// from there could be any build with any dependencies.
func (s *Service) libraryCandidates() ([]string, string) {
	dirs := s.binDirs()
	var paths []string
	for _, dir := range dirs {
		for _, name := range libraryNames {
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				paths = append(paths, p)
			}
		}
	}
	if len(dirs) == 0 {
		return nil, "<userData>/bin"
	}
	return paths, strings.Join(dirs, " or ")
}

// binDirs are where the native files are looked for, best first: the app's
// own resources, then the configured bin directory.
func (s *Service) binDirs() []string {
	var dirs []string
	if res, err := mygo.App.Path(mygo.PathResources); err == nil {
		plat := runtime.GOOS + "-" + runtime.GOARCH
		dirs = append(dirs,
			filepath.Join(res, "bin"),
			filepath.Join(res, plat, "bin"),
			filepath.Join(res, "resources", "bin"),
			filepath.Join(res, "resources", plat, "bin"),
		)
	}
	if s.models != nil {
		if dir := s.models.BinDir(); dir != "" {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// VADModel is Silero VAD's model where the libraries are looked for, or ""
// when it is not installed: live subtitles then tell pauses by loudness.
func (s *Service) VADModel() string {
	for _, dir := range s.binDirs() {
		p := filepath.Join(dir, VADFile)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	return ""
}
