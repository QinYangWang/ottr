// Package models manages the local offline AI models Ottr runs, and where the
// native library that runs them lives.
package models

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Info describes a detected model on disk.
type Info struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`             // the family, sense_voice etc.; "asr" when unknown
	Engine    string `json:"engine,omitempty"` // EngineSherpa or EngineCrispASR
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	Installed bool   `json:"installed"`
	Error     string `json:"error,omitempty"`
}

const (
	KindSenseVoice = "sense_voice"
	KindFunASRNano = "funasr_nano"
	KindQwen3ASR   = "qwen3_asr"
	KindGGUF       = "gguf"

	EngineSherpa   = "sherpa"
	EngineCrispASR = "crispasr"
)

// ASRModel holds verified paths to one supported model family.
type ASRModel struct {
	Dir            string
	Kind           string
	Engine         string // EngineSherpa (default when empty) or EngineCrispASR
	Backend        string // CrispASR --backend hint (empty lets crispasr auto-detect from GGUF)
	GGUF           string // path to .gguf model file for EngineCrispASR
	Tokens         string
	Model          string
	EncoderAdaptor string
	LLM            string
	Embedding      string
	Tokenizer      string
	ConvFrontend   string
	Encoder        string
	Decoder        string
	Size           int64
}

// IsCrispASR reports whether this model runs on the CrispASR HTTP sidecar.
func (m ASRModel) IsCrispASR() bool {
	return m.Engine == EngineCrispASR || m.GGUF != ""
}

// errNotReady is a choice made before the database is open.
var errNotReady = errors.New("models are not ready")

// Manager finds and validates models in configured directories.
type Manager struct {
	mu        sync.Mutex
	db        *sql.DB
	modelsDir string
	binDir    string
	selected  string // the model the user chose, preferred by FindASRModel
}

// NewManager creates a manager given the base models and bin directories.
func NewManager(modelsDir, binDir string) *Manager {
	return &Manager{modelsDir: modelsDir, binDir: binDir}
}

// Open connects the manager to the database, where the chosen model and a
// models folder the user chose (MoveTo) are remembered across launches.
func (m *Manager) Open(db *sql.DB) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.db = db
	var selected string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'asr_model_dir'`).Scan(&selected); err == nil {
		m.selected = selected
	}
	var dir string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, modelsDirKey).Scan(&dir); err == nil && dir != "" {
		m.modelsDir = dir
	}
}

// Select makes one model directory the one FindASRModel returns, and remembers
// it. The directory is not checked here: ListModels says whether it is valid.
func (m *Manager) Select(dir string) error {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return errNotReady
	}
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('asr_model_dir', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, dir); err != nil {
		return err
	}
	m.mu.Lock()
	m.selected = dir
	m.mu.Unlock()
	return nil
}

// SelectedDir returns the model the user chose, or "" when none was chosen.
func (m *Manager) SelectedDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selected
}

// ModelsDir returns the folder models are installed in.
func (m *Manager) ModelsDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.modelsDir
}

// BinDir returns the folder the native ASR library and its dependencies are
// installed in, or "" when none was configured.
func (m *Manager) BinDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.binDir != "" {
		return m.binDir
	}
	// No folder was configured: the one beside the data files Ottr itself
	// writes to is the one an install puts them in.
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "Ottr", "bin")
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "bin")
	}
	return ""
}

// DiarizationModels returns the separate speaker segmentation and embedding
// models, which are not ASR choices and never appear in the model list.
func (m *Manager) DiarizationModels() (segmentation, embedding string, err error) {
	m.mu.Lock()
	dir := m.modelsDir
	m.mu.Unlock()
	root := filepath.Join(filepath.Dir(dir), "diarization")
	segmentation = filepath.Join(root, "pyannote", "model.onnx")
	embedding = filepath.Join(root, "eres2net.onnx")
	if !fileNonEmpty(segmentation) || !fileNonEmpty(embedding) {
		return "", "", errors.New("speaker diarization models are not installed")
	}
	return segmentation, embedding, nil
}

// SetDirs updates the search directories.
func (m *Manager) SetDirs(modelsDir, binDir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modelsDir = modelsDir
	m.binDir = binDir
}

// FindASRModel returns the model the user chose, or the first valid one in the
// models directory when none was chosen.
func (m *Manager) FindASRModel() (*ASRModel, error) {
	m.mu.Lock()
	dir := m.modelsDir
	selected := m.selected
	m.mu.Unlock()

	if selected != "" {
		mdl, err := inspectASRDir(selected)
		if err != nil {
			return nil, fmt.Errorf("the chosen ASR model in %s cannot be used, choose another in Models: %w", selected, err)
		}
		return mdl, nil
	}

	var dirs []string
	if dir != "" {
		dirs = append(dirs, dir)
	} else {
		if appData := os.Getenv("APPDATA"); appData != "" {
			dirs = append(dirs, filepath.Join(appData, "Ottr", "models"))
		}
		if exe, err := os.Executable(); err == nil {
			dirs = append(dirs, filepath.Join(filepath.Dir(exe), "models"))
		}
		dirs = append(dirs, "models")
	}

	var lastErr error
	for _, base := range dirs {
		if base == "" {
			continue
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			target := filepath.Join(base, e.Name())
			if mdl, err := inspectASRDir(target); err == nil {
				return mdl, nil
			} else {
				lastErr = err
			}
		}
		// Also inspect the base dir itself if it holds the files directly
		if mdl, err := inspectASRDir(base); err == nil {
			return mdl, nil
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("no valid ASR model found: %w", lastErr)
	}
	return nil, fmt.Errorf("no supported ASR model installed; use SenseVoice, FunASR Nano or Qwen3 ASR in %s", dir)
}

func inspectASRDir(dir string) (*ASRModel, error) {
	if tokens := filepath.Join(dir, "tokens.txt"); fileNonEmpty(tokens) {
		if model, err := findOnnx(dir, "model"); err == nil {
			return &ASRModel{Dir: dir, Kind: KindSenseVoice, Engine: EngineSherpa, Tokens: tokens, Model: model, Size: fileSizes(tokens, model)}, nil
		}
	}
	if tokenizer := findTokenizer(dir); tokenizer != "" {
		adaptor, adaptorErr := findOnnx(dir, "encoder_adaptor")
		llm, llmErr := findOnnx(dir, "llm")
		embedding, embeddingErr := findOnnx(dir, "embedding")
		if adaptorErr == nil && llmErr == nil && embeddingErr == nil {
			return &ASRModel{
				Dir: dir, Kind: KindFunASRNano, Engine: EngineSherpa, EncoderAdaptor: adaptor, LLM: llm, Embedding: embedding,
				Tokenizer: tokenizer, Size: fileSizes(adaptor, llm, embedding),
			}, nil
		}
		frontend, frontendErr := findOnnx(dir, "conv_frontend")
		encoder, encoderErr := findOnnx(dir, "encoder")
		decoder, decoderErr := findOnnx(dir, "decoder")
		if frontendErr == nil && encoderErr == nil && decoderErr == nil {
			return &ASRModel{
				Dir: dir, Kind: KindQwen3ASR, Engine: EngineSherpa, ConvFrontend: frontend, Encoder: encoder, Decoder: decoder,
				Tokenizer: tokenizer, Size: fileSizes(frontend, encoder, decoder),
			}, nil
		}
	}
	if gguf, err := findGGUF(dir); err == nil {
		kind, backend := classifyGGUF(filepath.Base(gguf))
		return &ASRModel{
			Dir:     dir,
			Kind:    kind,
			Engine:  EngineCrispASR,
			Backend: backend,
			GGUF:    gguf,
			Size:    fileSizes(gguf),
		}, nil
	}
	return nil, errors.New("not a supported SenseVoice, FunASR Nano, Qwen3 ASR or CrispASR GGUF model")
}

func findGGUF(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".gguf") {
			full := filepath.Join(dir, e.Name())
			if fileNonEmpty(full) {
				return full, nil
			}
		}
	}
	return "", fmt.Errorf("missing GGUF model in %s", dir)
}

func classifyGGUF(filename string) (kind, backend string) {
	lower := strings.ToLower(filename)
	switch {
	case strings.Contains(lower, "sensevoice"):
		return KindSenseVoice, "sensevoice"
	case strings.Contains(lower, "funasr") || strings.Contains(lower, "fun-asr"):
		return KindFunASRNano, "funasr"
	case strings.Contains(lower, "qwen3"):
		return KindQwen3ASR, "qwen3"
	default:
		return KindGGUF, ""
	}
}

func fileNonEmpty(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

func fileSizes(paths ...string) int64 {
	var total int64
	for _, path := range paths {
		if st, err := os.Stat(path); err == nil {
			total += st.Size()
		}
	}
	return total
}

// findTokenizer finds the Qwen3 tokenizer folder sherpa-onnx is given:
// Qwen3-0.6B/ in FunASR Nano's archive, tokenizer/ (vocab.json and
// merges.txt, no tokenizer.json) in Qwen3 ASR's, or the model folder itself.
func findTokenizer(dir string) string {
	candidate := filepath.Join(dir, "Qwen3-0.6B")
	if st, err := os.Stat(candidate); err == nil && st.IsDir() {
		return candidate
	}
	if sub := filepath.Join(dir, "tokenizer"); fileNonEmpty(filepath.Join(sub, "vocab.json")) {
		return sub
	}
	if fileNonEmpty(filepath.Join(dir, "tokenizer.json")) || fileNonEmpty(filepath.Join(dir, "vocab.json")) {
		return dir
	}
	return ""
}

func findOnnx(dir, prefix string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	// Prefer .int8.onnx for lower memory and faster CPU inference.
	var int8Match, generalMatch string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".onnx") {
			full := filepath.Join(dir, name)
			if strings.HasSuffix(name, ".int8.onnx") {
				int8Match = full
			} else if generalMatch == "" {
				generalMatch = full
			}
		}
	}
	if int8Match != "" {
		return int8Match, nil
	}
	if generalMatch != "" {
		return generalMatch, nil
	}
	return "", fmt.Errorf("missing %s ONNX model in %s", prefix, dir)
}

// displayName is a model as the window names it: the pinned entry its folder
// is, or else its family.
func displayName(mdl *ASRModel) string {
	if s, ok := supportedByID(filepath.Base(mdl.Dir)); ok && s.Kind == mdl.Kind {
		return s.Name
	}
	return modelDisplayName(mdl.Kind)
}

func modelDisplayName(kind string) string {
	switch kind {
	case KindSenseVoice:
		return "SenseVoice Small"
	case KindFunASRNano:
		return "FunASR Nano"
	case KindQwen3ASR:
		return "Qwen3 ASR 0.6B"
	case KindGGUF:
		return "CrispASR GGUF"
	default:
		return kind
	}
}

// CurrentName returns the selected model's display name, or an empty string
// when no supported model is available.
func (m *Manager) CurrentName() string {
	mdl, err := m.FindASRModel()
	if err != nil {
		return ""
	}
	return displayName(mdl)
}

// ListModels enumerates all known models in the models directory.
func (m *Manager) ListModels() ([]Info, error) {
	m.mu.Lock()
	dir := m.modelsDir
	m.mu.Unlock()

	var list []Info
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return list, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "test_wavs" || e.Name() == "Qwen3-0.6B" {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		info := Info{
			ID:   e.Name(),
			Name: e.Name(),
			Kind: "asr",
			Path: sub,
		}
		if mdl, err := inspectASRDir(sub); err == nil {
			info.Installed = true
			info.Kind = mdl.Kind
			info.Engine = mdl.Engine
			info.Name = displayName(mdl)
			info.SizeBytes = mdl.Size
		} else {
			info.Error = err.Error()
		}
		list = append(list, info)
	}
	return list, nil
}

// SmallestASRModel returns the smallest installed model this build can run.
// A live transcript is a provisional line read while recording, not the
// transcript itself: running it on the largest installed model costs most of a
// gigabyte of memory for a line that the full pass will replace. The full pass
// still uses the chosen model (FindASRModel).
func (m *Manager) SmallestASRModel() (*ASRModel, error) {
	m.mu.Lock()
	dir := m.modelsDir
	m.mu.Unlock()

	var best *ASRModel
	for _, base := range m.searchDirs(dir) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			mdl, err := inspectASRDir(filepath.Join(base, e.Name()))
			if err != nil || mdl.Size <= 0 {
				continue
			}
			if best == nil || mdl.Size < best.Size {
				best = mdl
			}
		}
	}
	if best != nil {
		return best, nil
	}
	// Nothing to choose between: whatever the user chose is all there is.
	return m.FindASRModel()
}

// searchDirs lists the folders a model may live in, the configured one first.
func (m *Manager) searchDirs(dir string) []string {
	if dir != "" {
		return []string{dir}
	}
	var dirs []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "Ottr", "models"))
	}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "models"))
	}
	return append(dirs, "models")
}
