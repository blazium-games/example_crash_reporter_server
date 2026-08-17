package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type ReportMeta struct {
	ID        string `json:"id"`
	AppID     string `json:"app_id"`
	Timestamp string `json:"timestamp"`
}

type Store struct {
	DataDir string
	mu      sync.Mutex
}

func Sanitize(id string) string {
	id = filepath.Base(id)
	id = strings.ReplaceAll(id, "..", "")
	return id
}

func (s *Store) Lock()   { s.mu.Lock() }
func (s *Store) Unlock() { s.mu.Unlock() }

func (s *Store) Dir(id string) string {
	return filepath.Join(s.DataDir, Sanitize(id))
}

func (s *Store) WriteJSON(path string, v any) error {
	encoded, err := json.MarshalIndent(v, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}

func (s *Store) ReadMetadata(id string) (map[string]any, error) {
	raw, err := os.ReadFile(filepath.Join(s.Dir(id), "metadata.json"))
	if err != nil {
		return nil, err
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil || meta == nil {
		meta = map[string]any{}
	}
	return meta, nil
}

func (s *Store) WriteMetadata(id string, meta map[string]any) error {
	return s.WriteJSON(filepath.Join(s.Dir(id), "metadata.json"), meta)
}

func (s *Store) List() ([]ReportMeta, error) {
	entries, err := os.ReadDir(s.DataDir)
	if err != nil {
		return nil, err
	}
	out := make([]ReportMeta, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.DataDir, e.Name(), "metadata.json"))
		if err != nil {
			continue
		}
		var meta ReportMeta
		if json.Unmarshal(raw, &meta) != nil {
			continue
		}
		if meta.ID == "" {
			meta.ID = e.Name()
		}
		out = append(out, meta)
	}
	return out, nil
}

func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
