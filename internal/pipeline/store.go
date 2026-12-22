package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store persists Task Pipeline definitions as isolated JSON files under dir.
// Storing outside azursql.db guarantees pipeline data errors never affect core app storage.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore creates a JSON-backed pipeline store pointing at dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// Dir returns the directory holding pipeline JSON files.
func (s *Store) Dir() string {
	return s.dir
}

// SanitizeID normalizes raw text into a safe filename slug (no separators or traversal).
func SanitizeID(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(lower))
	lastDash := false
	for i := 0; i < len(lower) && b.Len() < 64; i++ {
		c := lower[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if isAlnum || c == '_' || c == '-' {
			if c == '-' && lastDash {
				continue
			}
			b.WriteByte(c)
			lastDash = c == '-'
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-_")
	return slug
}

func (s *Store) filePathForID(id string) (string, error) {
	if id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return "", fmt.Errorf("invalid pipeline id %q", id)
	}
	if SanitizeID(id) != id {
		return "", fmt.Errorf("invalid pipeline id %q", id)
	}
	return filepath.Join(s.dir, id+".json"), nil
}

// List reads all valid pipeline JSON files. Corrupt or unreadable files are skipped
// and reported in Warnings rather than failing. Empty directories return an empty list.
func (s *Store) List() (ListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return ListResult{}, fmt.Errorf("create pipelines directory: %w", err)
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return ListResult{}, fmt.Errorf("read pipelines directory: %w", err)
	}

	res := ListResult{Pipelines: []Definition{}}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		fullPath := filepath.Join(s.dir, entry.Name())
		data, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Skipped unreadable pipeline file %s: %v", entry.Name(), readErr))
			continue
		}
		var def Definition
		if unmarshalErr := json.Unmarshal(data, &def); unmarshalErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Skipped invalid pipeline file %s: %v", entry.Name(), unmarshalErr))
			continue
		}
		if strings.TrimSpace(def.Name) == "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Skipped invalid pipeline file %s: missing name", entry.Name()))
			continue
		}
		baseID := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if safe := SanitizeID(def.ID); safe != "" {
			def.ID = safe
		} else if safe := SanitizeID(baseID); safe != "" {
			def.ID = safe
		} else {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Skipped invalid pipeline file %s: invalid id", entry.Name()))
			continue
		}
		res.Pipelines = append(res.Pipelines, def)
	}

	sort.Slice(res.Pipelines, func(i, j int) bool {
		li := strings.ToLower(res.Pipelines[i].Name)
		lj := strings.ToLower(res.Pipelines[j].Name)
		if li == lj {
			return res.Pipelines[i].ID < res.Pipelines[j].ID
		}
		return li < lj
	})

	return res, nil
}

// Save validates and atomically writes def as <id>.json.
func (s *Store) Save(def Definition) (Definition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	def.Name = strings.TrimSpace(def.Name)
	if def.Name == "" {
		return Definition{}, errors.New("pipeline name is required")
	}
	id := SanitizeID(def.ID)
	if id == "" {
		id = SanitizeID(def.Name)
	}
	if id == "" {
		id = fmt.Sprintf("pipeline-%d", time.Now().Unix())
	}
	def.ID = id
	def.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Definition{}, fmt.Errorf("create pipelines directory: %w", err)
	}
	if err := s.writeAtomicLocked(def); err != nil {
		return Definition{}, err
	}
	return def, nil
}

func (s *Store) writeAtomicLocked(def Definition) error {
	target, err := s.filePathForID(def.ID)
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal pipeline %s: %w", def.ID, err)
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return fmt.Errorf("write temp pipeline file: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		// Windows fallback when target cannot be replaced directly.
		_ = os.Remove(tmp)
		if writeErr := os.WriteFile(target, payload, 0o644); writeErr != nil {
			return fmt.Errorf("write pipeline file: %w", writeErr)
		}
	}
	return nil
}

// Delete removes <id>.json if it exists.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	target, err := s.filePathForID(id)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete pipeline %s: %w", id, err)
	}
	return nil
}
