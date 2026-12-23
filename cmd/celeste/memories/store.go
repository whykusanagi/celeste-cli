package memories

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/privfs"
)

// Store manages memory files on disk under a project-specific directory.
type Store struct {
	project, cwd string
	baseDir      string // e.g. ~/.celeste/projects/<hash>/memories/
}

// NewStore creates a Store for the given project directory.
// It derives a hash-based path under ~/.celeste/projects/<hash>/memories/.
func NewStore(projectDir string) *Store {
	homeDir, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(homeDir) {
		return &Store{}
	}
	root := projectRoot(projectDir)
	base := filepath.Join(homeDir, ".celeste", "projects", projectHash(root), "memories")
	return &Store{baseDir: base, project: root, cwd: projectDir}
}

// NewStoreWithBase creates a Store with an explicit base directory (useful for testing).
func NewStoreWithBase(baseDir string) *Store {
	return &Store{baseDir: baseDir}
}

// BaseDir returns the store's base directory.
func (s *Store) BaseDir() string {
	return s.baseDir
}

// Save writes a memory to disk as a markdown file.
func (s *Store) Save(memory *Memory) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return s.save(memory)
}

func (s *Store) save(memory *Memory) error {
	slug := sanitizeFilename(memory.Name)
	if slug == "" || slug == "memory" {
		return fmt.Errorf("memory name is required")
	}
	if err := privfs.MkdirAll(s.baseDir); err != nil {
		return fmt.Errorf("failed to create memories directory: %w", err)
	}
	path := filepath.Join(s.baseDir, sanitizeFilename(memory.Name)+".md")
	idx, err := LoadIndex(filepath.Join(s.baseDir, "MEMORY.md"))
	if err != nil {
		return err
	}
	if err = atomicfile.Write(path, memory.Serialize(), privfs.FilePerm); err != nil {
		return err
	}
	_ = idx.Add(IndexEntry{Name: memory.Name, File: filepath.Base(path), Description: strings.Join(strings.Fields(memory.Description), " ")})
	return idx.Save()
}

// Load reads a memory by name from disk.
func (s *Store) Load(name string) (*Memory, error) {
	path := filepath.Join(s.baseDir, sanitizeFilename(name)+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("memory '%s' not found: %w", name, err)
	}
	return ParseMemory(data)
}

// Delete removes a memory file by name.
func (s *Store) Delete(name string) error {
	if slug := sanitizeFilename(name); slug == "" || slug == "memory" {
		return fmt.Errorf("invalid memory name")
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(s.baseDir, sanitizeFilename(name)+".md")
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to delete memory '%s': %w", name, err)
	}
	idx, err := LoadIndex(filepath.Join(s.baseDir, "MEMORY.md"))
	if err != nil {
		return err
	}
	if idx.Remove(name) == nil {
		return idx.Save()
	}
	return nil
}

// List returns all memories in the store.
func (s *Store) List() ([]*Memory, error) {
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var memories []*Memory
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		if entry.Name() == "MEMORY.md" {
			continue // skip the index file
		}
		data, err := os.ReadFile(filepath.Join(s.baseDir, entry.Name()))
		if err != nil {
			continue
		}
		m, err := ParseMemory(data)
		if err != nil {
			continue
		}
		memories = append(memories, m)
	}
	return memories, nil
}

// sanitizeFilename converts a memory name to a safe filename.
func sanitizeFilename(name string) string {
	// Replace spaces and unsafe chars with hyphens, lowercase.
	safe := strings.ToLower(name)
	safe = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		if r == ' ' {
			return '-'
		}
		return -1
	}, safe)
	// Collapse multiple hyphens.
	for strings.Contains(safe, "--") {
		safe = strings.ReplaceAll(safe, "--", "-")
	}
	return strings.Trim(safe, "-")
}
