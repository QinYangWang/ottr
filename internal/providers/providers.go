// Package providers keeps the AI providers the user added: OpenAI-compatible
// endpoints, each with its key and model, that translation and summaries both
// use. They live in the settings table as one JSON list under ai_providers.
package providers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// AI is one AI provider: where it is, the key it takes (none for a local
// one), the model to ask, how hard it thinks, and optional custom HTTP headers.
type AI struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
	// Thinking is the level its model is asked to think at: one of
	// ThinkingStops, sent as the provider asks for it (ThinkingFields).
	Thinking string `json:"thinking,omitempty"`
	// Headers are optional custom HTTP headers merged over any preset defaults.
	Headers map[string]string `json:"headers,omitempty"`
}

// Provider is a configured OpenAI-compatible AI endpoint.
type Provider = AI

// ErrIncomplete is a provider without an address or a model.
var ErrIncomplete = errors.New("an AI provider needs an address and a model")

// key is the settings row the list is stored in.
const key = "ai_providers"

// writeMu makes the changes of every Store one at a time: the translation and
// summary services each open one over the same database.
var writeMu sync.Mutex

// Store reads and writes the list. It keeps nothing in memory, so that every
// Store over a database sees the same list.
type Store struct {
	db *sql.DB
}

// Open returns the store of a database.
func Open(db *sql.DB) *Store { return &Store{db: db} }

// List returns the providers in the order they were added. Before the list,
// translation and summaries each kept one endpoint; the first List turns them
// into providers and saves the list.
func (s *Store) List() ([]AI, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("AI providers are not ready")
	}
	if list, ok, err := s.read(); err != nil || ok {
		return list, err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return s.listLocked()
}

// read returns the saved list, and whether there is one.
func (s *Store) read() ([]AI, bool, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var list []AI
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, true, fmt.Errorf("read AI providers: %w", err)
	}
	return list, true, nil
}

// listLocked is List with writeMu held, so that a change reads the list it
// writes back.
func (s *Store) listLocked() ([]AI, error) {
	if list, ok, err := s.read(); err != nil || ok {
		return list, err
	}
	list := s.legacy()
	return list, s.write(list)
}

// legacy is what was saved before the list: the translation providers of
// trans_providers, the one custom translation endpoint (ID "custom", the ID
// its choice was saved as), and the summaries' endpoint (ID "llm"), each once.
func (s *Store) legacy() []AI {
	get := func(k string) string {
		var v string
		_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, k).Scan(&v)
		return strings.TrimSpace(v)
	}
	var list []AI
	add := func(p AI) {
		if p.BaseURL == "" {
			return
		}
		for _, have := range list {
			if Same(have, p) {
				return
			}
		}
		if p.Name == "" {
			p.Name = HostOf(p.BaseURL)
		}
		list = append(list, p)
	}
	var added []AI
	if raw := get("trans_providers"); raw != "" && json.Unmarshal([]byte(raw), &added) == nil {
		for _, p := range added {
			add(p)
		}
	}
	add(AI{ID: "custom", BaseURL: get("trans_base_url"), APIKey: get("trans_api_key"), Model: get("trans_model")})
	add(AI{ID: "llm", BaseURL: get("llm_base_url"), APIKey: get("llm_api_key"), Model: get("llm_model")})
	return list
}

// Same says whether two providers are one endpoint: the same address, key
// and model.
func Same(a, b AI) bool {
	return strings.TrimRight(a.BaseURL, "/") == strings.TrimRight(b.BaseURL, "/") && a.APIKey == b.APIKey && a.Model == b.Model
}

func (s *Store) write(list []AI) error {
	if list == nil {
		list = []AI{}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(raw))
	return err
}

// Find returns the provider with the ID.
func (s *Store) Find(id string) (AI, bool) {
	if id == "" {
		return AI{}, false
	}
	list, err := s.List()
	if err != nil {
		return AI{}, false
	}
	i := slices.IndexFunc(list, func(p AI) bool { return p.ID == id })
	if i < 0 {
		return AI{}, false
	}
	return list[i], true
}

// Save adds p, or, when its ID is one of the list's, replaces that one. A new
// provider gets an ID; one without a name is named for its host.
func (s *Store) Save(p AI) (AI, error) {
	p.Name, p.BaseURL = strings.TrimSpace(p.Name), strings.TrimSpace(p.BaseURL)
	p.APIKey, p.Model = strings.TrimSpace(p.APIKey), strings.TrimSpace(p.Model)
	p.Headers = CleanHeaders(p.Headers)
	if p.BaseURL == "" || p.Model == "" {
		return AI{}, ErrIncomplete
	}
	if !slices.Contains(ThinkingStops(p.BaseURL), p.Thinking) {
		p.Thinking = ""
	}
	if p.Name == "" {
		p.Name = HostOf(p.BaseURL)
	}
	if s == nil || s.db == nil {
		return AI{}, errors.New("AI providers are not ready")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	list, err := s.listLocked()
	if err != nil {
		return AI{}, err
	}
	if i := slices.IndexFunc(list, func(have AI) bool { return p.ID != "" && have.ID == p.ID }); i >= 0 {
		list[i] = p
	} else {
		p.ID = fmt.Sprintf("ai%d", time.Now().UnixNano())
		list = append(list, p)
	}
	return p, s.write(list)
}

// Remove takes a provider off the list.
func (s *Store) Remove(id string) error {
	if s == nil || s.db == nil {
		return errors.New("AI providers are not ready")
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	list, err := s.listLocked()
	if err != nil {
		return err
	}
	return s.write(slices.DeleteFunc(list, func(p AI) bool { return p.ID == id }))
}

// HostOf is the host an endpoint is at, the name a provider goes by when it
// was given none.
func HostOf(baseURL string) string {
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimSpace(baseURL)
}

// CleanHeaders trims whitespace on header names and values, dropping blank
// entries. Returns nil when no valid headers remain.
func CleanHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" || strings.ContainsAny(k, "\r\n:") || strings.ContainsAny(v, "\r\n") {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ParseHeaders parses newline-separated "Header-Name: value" lines into a
// cleaned header map.
func ParseHeaders(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return CleanHeaders(out)
}

// FormatHeaders formats a header map as sorted "Key: Value" lines for editing.
func FormatHeaders(h map[string]string) string {
	clean := CleanHeaders(h)
	if len(clean) == 0 {
		return ""
	}
	keys := make([]string, 0, len(clean))
	for k := range clean {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + ": " + clean[k]
	}
	return strings.Join(lines, "\n")
}
