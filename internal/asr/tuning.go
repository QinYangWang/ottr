package asr

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	tuningSettingsKey        = "asr_tuning"
	tuningPresetsSettingsKey = "asr_tuning_presets"
)

// Tuning holds advanced VAD gating, live segmentation, and decoder threshold
// controls passed to CrispASR.
type Tuning struct {
	PresetID           string  `json:"presetId,omitempty"`
	Sensitivity        string  `json:"sensitivity"`        // "conservative" | "balanced" | "aggressive"
	SuppressNST        bool    `json:"suppressNst"`        // -sns
	Verbatim           bool    `json:"verbatim,omitempty"` // keep disfluencies in live Cohere captions
	FilterHallucinated bool    `json:"filterHallucinated"` // filter BGM/music hallucination patterns
	VADThreshold       float64 `json:"vadThreshold"`       // 0.20 .. 0.90
	VADMinSpeechMs     int     `json:"vadMinSpeechMs"`     // 100 .. 1500
	SilenceFinalMs     int     `json:"silenceFinalMs"`     // 200 .. 2000
	MaxUtteranceSec    int     `json:"maxUtteranceSec"`    // 3 .. 30
}

// TuningPreset is a named VAD & decoding configuration (built-in or saved by
// the user).
type TuningPreset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Detail  string `json:"detail,omitempty"`
	Builtin bool   `json:"builtin,omitempty"`
	Tuning  Tuning `json:"tuning"`
}

// Defaults shared by DefaultTuning and Normalized. Trailing silence is what
// closes a live subtitle line: Japanese speech pauses hundreds of milliseconds
// between words, so a shorter window cuts sentences into fragments that the
// recognizer then decodes without their context. Measured against a full-file
// transcript on a 24-minute Japanese video, raising the window from 450 ms to
// 800 ms and the utterance cap from 8 s to 15 s cut live subtitle character
// error from 17.6% to 10.0% (TestDefaultTuningKeepsSentencesTogether).
const (
	defaultSilenceFinalMs  = 800
	defaultMaxUtteranceSec = 15
)

// DefaultTuning returns the balanced default VAD & decoding settings.
func DefaultTuning() Tuning {
	return Tuning{
		PresetID:           "balanced",
		Sensitivity:        "conservative",
		SuppressNST:        true,
		FilterHallucinated: true,
		VADThreshold:       0.68,
		VADMinSpeechMs:     400,
		SilenceFinalMs:     defaultSilenceFinalMs,
		MaxUtteranceSec:    defaultMaxUtteranceSec,
	}
}

// Normalized clamps every numeric field into a safe range and fills invalid
// sensitivity values with "conservative".
func (t Tuning) Normalized() Tuning {
	switch t.Sensitivity {
	case "conservative", "balanced", "aggressive":
	default:
		t.Sensitivity = "conservative"
	}
	if t.VADThreshold <= 0 || math.IsNaN(t.VADThreshold) || math.IsInf(t.VADThreshold, 0) {
		t.VADThreshold = 0.68
	}
	t.VADThreshold = math.Round(min(max(t.VADThreshold, 0.20), 0.90)*100) / 100
	if t.VADMinSpeechMs <= 0 {
		t.VADMinSpeechMs = 400
	}
	t.VADMinSpeechMs = min(max(t.VADMinSpeechMs, 100), 1500)
	if t.SilenceFinalMs <= 0 {
		t.SilenceFinalMs = defaultSilenceFinalMs
	}
	t.SilenceFinalMs = min(max(t.SilenceFinalMs, 200), 2000)
	if t.MaxUtteranceSec <= 0 {
		t.MaxUtteranceSec = defaultMaxUtteranceSec
	}
	t.MaxUtteranceSec = min(max(t.MaxUtteranceSec, 3), 30)
	return t
}

// SameValues reports whether two Tuning values carry the same effective
// parameters (ignoring PresetID).
func (t Tuning) SameValues(other Tuning) bool {
	a, b := t.Normalized(), other.Normalized()
	return a.Sensitivity == b.Sensitivity &&
		a.SuppressNST == b.SuppressNST &&
		a.Verbatim == b.Verbatim &&
		a.FilterHallucinated == b.FilterHallucinated &&
		math.Abs(a.VADThreshold-b.VADThreshold) < 0.005 &&
		a.VADMinSpeechMs == b.VADMinSpeechMs &&
		a.SilenceFinalMs == b.SilenceFinalMs &&
		a.MaxUtteranceSec == b.MaxUtteranceSec
}

// BuiltinTuningPresets returns the built-in VAD & decoding preset templates.
func BuiltinTuningPresets() []TuningPreset {
	return []TuningPreset{
		{
			ID:      "balanced",
			Name:    "Balanced (Default)",
			Detail:  "Good for videos & calls with light BGM",
			Builtin: true,
			Tuning:  DefaultTuning(),
		},
		{
			ID:      "anti_bgm",
			Name:    "Strong BGM filter",
			Detail:  "Strict VAD & decoder thresholds for anime, games & loud music",
			Builtin: true,
			Tuning: Tuning{
				PresetID:           "anti_bgm",
				Sensitivity:        "conservative",
				SuppressNST:        true,
				FilterHallucinated: true,
				VADThreshold:       0.78,
				VADMinSpeechMs:     500,
				SilenceFinalMs:     400,
				MaxUtteranceSec:    7,
			},
		},
		{
			ID:      "quiet_voice",
			Name:    "Quiet speech",
			Detail:  "Lower VAD threshold for soft voices in quiet rooms",
			Builtin: true,
			Tuning: Tuning{
				PresetID:           "quiet_voice",
				Sensitivity:        "balanced",
				SuppressNST:        true,
				FilterHallucinated: true,
				VADThreshold:       0.48,
				VADMinSpeechMs:     250,
				SilenceFinalMs:     600,
				MaxUtteranceSec:    10,
			},
		},
		{
			ID:      "mixed_speech",
			Name:    "Mixed speech (ZH/JA or ZH/EN)",
			Detail:  "Choose Auto for language. Keep short speech and allow longer pauses.",
			Builtin: true,
			Tuning: Tuning{
				PresetID:           "mixed_speech",
				Sensitivity:        "balanced",
				SuppressNST:        true,
				Verbatim:           true,
				FilterHallucinated: true,
				VADThreshold:       0.52,
				VADMinSpeechMs:     200,
				SilenceFinalMs:     1000,
				MaxUtteranceSec:    18,
			},
		},
		{
			ID:      "meeting",
			Name:    "Meeting / Long sentences",
			Detail:  "Longer pause tolerance and sentence window for discussions",
			Builtin: true,
			Tuning: Tuning{
				PresetID:           "meeting",
				Sensitivity:        "balanced",
				SuppressNST:        true,
				FilterHallucinated: false,
				VADThreshold:       0.55,
				VADMinSpeechMs:     300,
				SilenceFinalMs:     800,
				MaxUtteranceSec:    15,
			},
		},
	}
}

// GetTuning reads the saved ASR tuning settings, falling back to DefaultTuning.
func (s *Service) GetTuning() Tuning {
	db, err := s.store()
	if err != nil {
		return DefaultTuning()
	}
	var raw string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, tuningSettingsKey).Scan(&raw); err != nil || strings.TrimSpace(raw) == "" {
		return DefaultTuning()
	}
	t := DefaultTuning()
	t.PresetID = ""
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return DefaultTuning()
	}
	return t.Normalized()
}

// SaveTuning validates and persists active ASR tuning settings.
func (s *Service) SaveTuning(t Tuning) (Tuning, error) {
	t = t.Normalized()
	db, err := s.store()
	if err != nil {
		return t, err
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return t, err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, tuningSettingsKey, string(raw))
	return t, err
}

func (s *Service) customTuningPresets() []TuningPreset {
	db, err := s.store()
	if err != nil {
		return nil
	}
	var raw string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, tuningPresetsSettingsKey).Scan(&raw); err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	var list []TuningPreset
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil
	}
	out := make([]TuningPreset, 0, len(list))
	for _, p := range list {
		p.Name = strings.TrimSpace(p.Name)
		if p.ID == "" || p.Name == "" {
			continue
		}
		p.Builtin = false
		p.Tuning = p.Tuning.Normalized()
		p.Tuning.PresetID = p.ID
		out = append(out, p)
	}
	return out
}

func (s *Service) writeCustomTuningPresets(list []TuningPreset) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	if list == nil {
		list = []TuningPreset{}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, tuningPresetsSettingsKey, string(raw))
	return err
}

// TuningPresets returns all built-in templates followed by user-saved custom
// presets.
func (s *Service) TuningPresets() []TuningPreset {
	out := BuiltinTuningPresets()
	out = append(out, s.customTuningPresets()...)
	return out
}

// SaveCustomPreset stores t as a named user preset (updating an existing
// custom preset with the same name) and activates it.
func (s *Service) SaveCustomPreset(name string, t Tuning) (TuningPreset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return TuningPreset{}, errors.New("preset name is required")
	}
	t = t.Normalized()
	custom := s.customTuningPresets()
	idx := slices.IndexFunc(custom, func(p TuningPreset) bool {
		return strings.EqualFold(p.Name, name)
	})
	var preset TuningPreset
	if idx >= 0 {
		preset = custom[idx]
		preset.Name = name
		t.PresetID = preset.ID
		preset.Tuning = t
		custom[idx] = preset
	} else {
		id := fmt.Sprintf("custom-%d", time.Now().UnixNano())
		t.PresetID = id
		preset = TuningPreset{
			ID:     id,
			Name:   name,
			Tuning: t,
		}
		custom = append(custom, preset)
	}
	if err := s.writeCustomTuningPresets(custom); err != nil {
		return TuningPreset{}, err
	}
	if _, err := s.SaveTuning(t); err != nil {
		return TuningPreset{}, err
	}
	return preset, nil
}

// DeleteCustomPreset removes a user-saved preset by ID.
func (s *Service) DeleteCustomPreset(id string) error {
	custom := s.customTuningPresets()
	next := slices.DeleteFunc(custom, func(p TuningPreset) bool { return p.ID == id })
	if err := s.writeCustomTuningPresets(next); err != nil {
		return err
	}
	cur := s.GetTuning()
	if cur.PresetID == id {
		cur.PresetID = ""
		_, _ = s.SaveTuning(cur)
	}
	return nil
}
