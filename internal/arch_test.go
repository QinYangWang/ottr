package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(wd)
}

func walkGoFiles(t *testing.T, root string, includeTests bool) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "dist" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(p, "_test.go") {
			return nil
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func relSlash(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

// TestArchNoStaticSherpaLink enforces ADR-0001 and ADR-0003: sherpa-onnx is
// loaded at runtime via our cgo shim, never linked at build time.
func TestArchNoStaticSherpaLink(t *testing.T) {
	root := repoRoot(t)
	re := regexp.MustCompile(`sherpa-onnx-go|#cgo\s+LDFLAGS.*sherpa`)

	goMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if re.Match(goMod) {
		t.Errorf("go.mod must not link sherpa-onnx at build time")
	}
	for _, f := range walkGoFiles(t, root, true) {
		rel := relSlash(root, f)
		if rel == "internal/arch_test.go" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if re.Match(data) {
			t.Errorf("%s must not statically link sherpa-onnx (ADR-0001/ADR-0003)", rel)
		}
	}
}

// TestArchNativeCgoStubParity enforces that every exported symbol in
// internal/asr/native/*_cgo.go has a matching stub in *_stub.go so
// CGO_ENABLED=0 builds stay in lockstep.
func TestArchNativeCgoStubParity(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "internal", "asr", "native")
	cgoSyms := map[string]bool{}
	stubSyms := map[string]bool{}

	collect := func(pattern string, dst map[string]bool) {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		for _, m := range matches {
			f, err := parser.ParseFile(fset, m, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", m, err)
			}
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if !d.Name.IsExported() {
						continue
					}
					key := d.Name.Name
					if d.Recv != nil && len(d.Recv.List) > 0 {
						key = recvTypeName(d.Recv.List[0].Type) + "." + key
					}
					dst[key] = true
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() {
							dst["type:"+ts.Name.Name] = true
						}
					}
				}
			}
		}
	}

	collect("*_cgo.go", cgoSyms)
	collect("*_stub.go", stubSyms)

	for sym := range cgoSyms {
		if !stubSyms[sym] {
			t.Errorf("internal/asr/native: exported cgo symbol %q missing in *_stub.go", sym)
		}
	}
	for sym := range stubSyms {
		if !cgoSyms[sym] {
			t.Errorf("internal/asr/native: exported stub symbol %q missing in *_cgo.go", sym)
		}
	}
}

func recvTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return recvTypeName(e.X)
	default:
		return ""
	}
}

// TestArchNoExternalMediaExec enforces ADR-0002, ADR-0003 and ADR-0005: no
// external media program is spawned; os/exec is restricted to the ASR worker
// self-reexec and the optional CrispASR HTTP sidecar.
func TestArchNoExternalMediaExec(t *testing.T) {
	root := repoRoot(t)
	allowed := map[string]bool{
		"internal/asr/worker_client.go":           true,
		"internal/asr/worker_priority_other.go":   true,
		"internal/asr/worker_priority_windows.go": true,
		"internal/asr/crispasr_client.go":         true,
	}
	fset := token.NewFileSet()
	for _, f := range walkGoFiles(t, root, false) {
		rel := relSlash(root, f)
		if allowed[rel] {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "os/exec" {
				t.Errorf("%s imports os/exec, forbidden by ADR-0002 (only ASR self-reexec worker may use os/exec)", rel)
			}
		}
	}
}

// TestArchLayerImportBoundaries enforces Ottr's module dependency direction:
//   - internal/native must not import SQL/storage or internal/asr/native
//   - services (internal/* outside internal/native) must not import internal/native
//   - internal/capture must not import internal/asr
func TestArchLayerImportBoundaries(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, f := range walkGoFiles(t, filepath.Join(root, "internal"), false) {
		rel := relSlash(root, f)
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case strings.HasPrefix(rel, "internal/native/"):
				if path == "database/sql" || path == "modernc.org/sqlite" ||
					path == "ottr/internal/storage" || path == "ottr/internal/asr/native" {
					t.Errorf("%s must not import %q", rel, path)
				}
			case strings.HasPrefix(rel, "internal/capture/"):
				if path == "ottr/internal/asr" || strings.HasPrefix(path, "ottr/internal/asr/") {
					t.Errorf("%s must not import %q (use LiveStarter/LiveWriter interfaces)", rel, path)
				}
				if path == "ottr/internal/native" || strings.HasPrefix(path, "ottr/internal/native/") {
					t.Errorf("%s must not import %q", rel, path)
				}
			default:
				if path == "ottr/internal/native" || strings.HasPrefix(path, "ottr/internal/native/") {
					t.Errorf("service %s must not import UI package %q", rel, path)
				}
			}
		}
	}
}

// TestArchCgoConfined enforces that import "C" stays inside the three native
// boundary packages: internal/asr/native, internal/capture, and internal/media.
func TestArchCgoConfined(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, f := range walkGoFiles(t, root, true) {
		rel := relSlash(root, f)
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path != "C" {
				continue
			}
			if !strings.HasPrefix(rel, "internal/asr/native/") &&
				!strings.HasPrefix(rel, "internal/capture/") &&
				!strings.HasPrefix(rel, "internal/media/") {
				t.Errorf("%s imports \"C\" outside internal/{asr/native,capture,media}", rel)
			}
		}
	}
}

// TestArchNoAdHocPrints enforces no fmt.Print* or builtin println in shipped
// library and studio code.
func TestArchNoAdHocPrints(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, sub := range []string{"internal", "cmd/studio"} {
		for _, f := range walkGoFiles(t, filepath.Join(root, sub), false) {
			rel := relSlash(root, f)
			parsed, err := parser.ParseFile(fset, f, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := call.Fun.(type) {
				case *ast.Ident:
					if fn.Name == "println" || fn.Name == "print" {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d: ad-hoc builtin %s() in shipped code", rel, pos.Line, fn.Name)
					}
				case *ast.SelectorExpr:
					if id, ok := fn.X.(*ast.Ident); ok && id.Name == "fmt" && strings.HasPrefix(fn.Sel.Name, "Print") {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d: ad-hoc fmt.%s in shipped code", rel, pos.Line, fn.Sel.Name)
					}
				}
				return true
			})
		}
	}
}

// TestArchNoWebviewDeps enforces that no webview/HTML/JS UI dependency enters go.mod.
func TestArchNoWebviewDeps(t *testing.T) {
	root := repoRoot(t)
	goMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?i)\b(webview|wails|lorca|astilectron)\b`)
	if m := re.Find(goMod); m != nil {
		t.Errorf("go.mod must not include webview dependency %q", string(m))
	}
}

// TestArchNoAppDataInTests enforces that tests use temp directories rather than
// touching the user's %APPDATA%\Ottr directory.
func TestArchNoAppDataInTests(t *testing.T) {
	root := repoRoot(t)
	allowed := map[string]bool{
		"internal/arch_test.go":     true,
		"internal/asr/real_test.go": true, // read-only os.Stat to skip when diarization models are absent
	}
	for _, f := range walkGoFiles(t, root, true) {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		rel := relSlash(root, f)
		if allowed[rel] {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(data)), "appdata") {
			t.Errorf("%s references APPDATA; tests must use t.TempDir()", rel)
		}
	}
}

// TestArchI18nStringsTranslated enforces that every string literal passed to
// a.tr(...) or a.trf(...) in internal/native has a non-empty Chinese entry in
// internal/native/i18n.go.
func TestArchI18nStringsTranslated(t *testing.T) {
	root := repoRoot(t)
	i18nPath := filepath.Join(root, "internal", "native", "i18n.go")
	fset := token.NewFileSet()
	i18nFile, err := parser.ParseFile(fset, i18nPath, nil, 0)
	if err != nil {
		t.Fatalf("parse i18n.go: %v", err)
	}
	zhKeys := map[string]string{}
	ast.Inspect(i18nFile, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		kLit, ok1 := kv.Key.(*ast.BasicLit)
		vLit, ok2 := kv.Value.(*ast.BasicLit)
		if !ok1 || !ok2 || kLit.Kind != token.STRING || vLit.Kind != token.STRING {
			return true
		}
		k, err1 := strconv.Unquote(kLit.Value)
		v, err2 := strconv.Unquote(vLit.Value)
		if err1 == nil && err2 == nil {
			zhKeys[k] = v
		}
		return true
	})
	if len(zhKeys) == 0 {
		t.Fatal("failed to parse any translation keys from internal/native/i18n.go")
	}

	nativeDir := filepath.Join(root, "internal", "native")
	entries, err := os.ReadDir(nativeDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") ||
			strings.HasSuffix(e.Name(), "_test.go") || e.Name() == "i18n.go" {
			continue
		}
		p := filepath.Join(nativeDir, e.Name())
		parsed, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "tr" && sel.Sel.Name != "trf") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil || key == "" {
				return true
			}
			val, exists := zhKeys[key]
			if !exists || strings.TrimSpace(val) == "" {
				pos := fset.Position(lit.Pos())
				t.Errorf("internal/native/%s:%d: %s(%q) missing Chinese translation in internal/native/i18n.go",
					e.Name(), pos.Line, sel.Sel.Name, key)
			}
			return true
		})
	}
}

// TestArchNoIgnoredTimeParseErrors prevents silently discarding time.Parse
// errors into "_" in shipped code (recurring failure mode observed in 8/9
// blinded ablation runs).
func TestArchNoIgnoredTimeParseErrors(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, sub := range []string{"internal", "cmd/studio"} {
		for _, f := range walkGoFiles(t, filepath.Join(root, sub), false) {
			rel := relSlash(root, f)
			parsed, err := parser.ParseFile(fset, f, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok || len(assign.Rhs) != 1 || len(assign.Lhs) != 2 {
					return true
				}
				call, ok := assign.Rhs[0].(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Parse" {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || pkg.Name != "time" {
					return true
				}
				if blank, ok := assign.Lhs[1].(*ast.Ident); ok && blank.Name == "_" {
					pos := fset.Position(assign.Pos())
					t.Errorf("%s:%d: time.Parse error must not be discarded into '_'", rel, pos.Line)
				}
				return true
			})
		}
	}
}
