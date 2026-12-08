package asr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"ottr/internal/models"
)

func TestRuntimePrefersTheAppsOwnResources(t *testing.T) {
	res := t.TempDir()
	bin := filepath.Join(res, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	bundled := filepath.Join(bin, CrispASRBinaryName(runtime.GOOS))
	if err := os.WriteFile(bundled, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	mygo.App.SetPath(mygo.PathResources, res)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, "") })

	userBin := t.TempDir()
	svc := NewService(nil, models.NewManager(t.TempDir(), userBin), nil)
	paths, dir := svc.crispASRCandidates()
	if len(paths) == 0 || paths[0] != bundled {
		t.Fatalf("candidates are %v, want the bundled binary first", paths)
	}
	if !strings.Contains(dir, bin) || !strings.Contains(dir, userBin) {
		t.Errorf("the error names %q, want both folders", dir)
	}
	if len(paths) != 1 {
		t.Errorf("candidates are %v, want only what exists", paths)
	}
}

func TestRuntimeFindsPlatformResourcesDuringGoRun(t *testing.T) {
	res := t.TempDir()
	bin := filepath.Join(res, runtime.GOOS+"-"+runtime.GOARCH, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	bundled := filepath.Join(bin, CrispASRBinaryName(runtime.GOOS))
	if err := os.WriteFile(bundled, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	mygo.App.SetPath(mygo.PathResources, res)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, "") })

	svc := NewService(nil, models.NewManager(t.TempDir(), t.TempDir()), nil)
	paths, _ := svc.crispASRCandidates()
	if len(paths) != 1 || paths[0] != bundled {
		t.Fatalf("candidates are %v, want %s", paths, bundled)
	}
}

func TestRuntimeFallsBackToTheBinDir(t *testing.T) {
	mygo.App.SetPath(mygo.PathResources, t.TempDir())
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, "") })

	bin := t.TempDir()
	manual := filepath.Join(bin, CrispASRBinaryName(runtime.GOOS))
	if err := os.WriteFile(manual, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, models.NewManager(t.TempDir(), bin), nil)
	paths, _ := svc.crispASRCandidates()
	if len(paths) != 1 || paths[0] != manual {
		t.Fatalf("candidates are %v, want %s", paths, manual)
	}
}

func TestRuntimeSaysWhereItLooked(t *testing.T) {
	mygo.App.SetPath(mygo.PathResources, t.TempDir())
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, "") })

	svc := NewService(nil, models.NewManager(t.TempDir(), t.TempDir()), nil)
	rt := svc.RuntimeStatus()
	if rt.OK() {
		t.Fatalf("a machine with no binary reports one: %+v", rt)
	}
	if !strings.Contains(rt.Err, CrispASRBinaryName(runtime.GOOS)) {
		t.Errorf("the error does not name the file: %q", rt.Err)
	}
}
