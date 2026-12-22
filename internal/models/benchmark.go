package models

import (
	"fmt"
	"path/filepath"
)

// BenchmarkModel resolves a specific file without touching the user's selection.
func BenchmarkModel(path string) (ASRModel, error) {
	kind, backend := classifyGGUF(filepath.Base(path))
	if !fileNonEmpty(path) || backend == "" {
		return ASRModel{}, fmt.Errorf("missing or unrecognized ASR model: %s", path)
	}
	return ASRModel{Dir: filepath.Dir(path), Kind: kind, Engine: EngineCrispASR, Backend: backend, GGUF: path}, nil
}
