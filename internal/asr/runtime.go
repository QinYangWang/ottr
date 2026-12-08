package asr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// Runtime is the state of the local CrispASR sidecar binary.
type Runtime struct {
	Path    string `json:"path,omitempty"`    // crispasr executable path
	Version string `json:"version,omitempty"` // crispasr version, e.g. "0.8.57"
	Err     string `json:"err,omitempty"`     // why CrispASR is not available
}

// OK reports whether CrispASR can run.
func (r Runtime) OK() bool { return r.Err == "" && r.Path != "" }

// RuntimeStatus verifies the CrispASR executable in Ottr's bin directories
// and caches the result by path.
func (s *Service) RuntimeStatus() Runtime {
	paths, dir := s.crispASRCandidates()
	if len(paths) == 0 {
		return Runtime{Err: fmt.Sprintf("crispasr binary is not in %s: put %s there", dir, CrispASRBinaryName(runtime.GOOS))}
	}
	s.rtMu.Lock()
	cached := s.rtCache
	s.rtMu.Unlock()
	if cached.OK() {
		for _, p := range paths {
			if p == cached.Path {
				return cached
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
		rt := Runtime{Path: p, Version: v}
		s.rtMu.Lock()
		s.rtCache = rt
		s.rtMu.Unlock()
		return rt
	}
	return Runtime{Err: lastErr}
}

func (s *Service) readyCrispASR() (string, error) {
	rt := s.RuntimeStatus()
	if !rt.OK() {
		return "", errors.New(rt.Err)
	}
	return rt.Path, nil
}

// VADModel locates the bundled FireRed VAD GGUF model (firered-vad.gguf) in
// Ottr's bin directories, or returns "" when absent.
func (s *Service) VADModel() string {
	for _, dir := range s.binDirs() {
		p := filepath.Join(dir, FireRedVADFile)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	return ""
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

// binDirs are the folders where CrispASR and FireRed VAD may live, in search
// order: packaged resources first, then platform resources during `go run`,
// then the user's configured bin folder.
func (s *Service) binDirs() []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	plat := runtime.GOOS + "-" + runtime.GOARCH
	if res, err := mygo.App.Path(mygo.PathResources); err == nil && res != "" {
		add(filepath.Join(res, "bin"))
		add(filepath.Join(res, plat, "bin"))
		add(filepath.Join(res, "resources", "bin"))
		add(filepath.Join(res, "resources", plat, "bin"))
	}
	if wd, err := os.Getwd(); err == nil {
		add(filepath.Join(wd, "resources", plat, "bin"))
		add(filepath.Join(wd, "resources", "bin"))
	}
	if s.models != nil {
		add(s.models.BinDir())
	}
	return dirs
}
