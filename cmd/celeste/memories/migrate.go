package memories

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/grimoire"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/privfs"
)

func projectHash(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return fmt.Sprintf("%x", sum[:8])
}

func projectRoot(dir string) string {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return absolute
	}
	if root, ok := grimoire.GitRoot(resolved); ok {
		return root
	}
	return resolved
}

func (s *Store) lock() (func(), error) {
	if !filelock.Supported || s.baseDir == "" {
		return nil, errors.New("private memory storage unavailable")
	}
	if err := privfs.MkdirAll(s.baseDir); err != nil {
		return nil, err
	}
	return filelock.Lock(filepath.Join(s.baseDir, ".writer.lock"), time.Second)
}

type migration struct {
	SourceSHA      string
	Destination    string
	DestinationSHA string
}

// Migrate imports only proven legacy cwd stores. No original is modified.
// A persisted receipt prevents a later delete from resurrecting an import.
// Entries without project metadata are associated only when the user visits
// that exact directory, never by guessing the meaning of a hash.
func (s *Store) Migrate() error {
	if s.project == "" || s.baseDir == "" {
		return nil
	}
	projects := filepath.Dir(filepath.Dir(s.baseDir))
	dirs, err := os.ReadDir(projects)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	target := projectHash(s.project)
	var sources []string
	for _, d := range dirs {
		if d.IsDir() && len(d.Name()) == 16 && d.Name() != target {
			if info, err := os.Lstat(filepath.Join(projects, d.Name(), "memories")); err == nil && info.IsDir() {
				sources = append(sources, d.Name())
			}
		}
	}
	if len(sources) == 0 {
		return nil
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	manifest := filepath.Join(s.baseDir, ".cwd-migration.json")
	receipts := map[string]migration{}
	if data, err := os.ReadFile(manifest); err == nil {
		if json.Unmarshal(data, &receipts) != nil || receipts == nil {
			return errors.New("invalid memory migration manifest")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// The same hashes are inspected only once per worktree. A later
	// first visit to an exact legacy cwd still imports its unkeyed notes.
	for _, src := range sources {
		marker := "scan/" + src
		if projectHash(s.cwd) == src {
			marker = "visit/" + src
		}
		if _, done := receipts[marker]; done {
			continue
		}
		source := NewStoreWithBase(filepath.Join(projects, src, "memories"))
		err := source.visit(context.Background(), func(file string, m *Memory) (bool, error) {
			if m.Project != "" {
				if !filepath.IsAbs(m.Project) || projectHash(m.Project) != src || projectRoot(m.Project) != s.project {
					return true, nil
				}
			} else if projectHash(s.cwd) != src {
				return true, nil
			}
			key := src + "/" + file
			if _, exists := receipts[key]; exists {
				return true, nil
			}
			origin := fmt.Sprintf("%x", sha256.Sum256(m.Serialize()))
			slug := sanitizeFilename(m.Name)
			if slug == "" || slug == "memory" {
				return true, nil
			}
			for i := 0; ; i++ {
				if i > 0 {
					m.Name = fmt.Sprintf("%s-%s-%d", slug, src, i)
				}
				path := filepath.Join(s.baseDir, sanitizeFilename(m.Name)+".md")
				data, err := os.ReadFile(path)
				if os.IsNotExist(err) || err == nil && bytes.Equal(data, m.Serialize()) {
					if err := s.save(m); err != nil {
						return false, err
					}
					receipts[key] = migration{origin, filepath.Base(path), fmt.Sprintf("%x", sha256.Sum256(m.Serialize()))}
					b, err := json.MarshalIndent(receipts, "", "  ")
					if err != nil {
						return false, err
					}
					return true, atomicfile.Write(manifest, b, privfs.FilePerm)
				}
				if err != nil {
					return false, err
				}
			}
		})
		if err != nil {
			return err
		}
		receipts[marker] = migration{}
		receipts["scan/"+src] = migration{}
		b, err := json.MarshalIndent(receipts, "", "  ")
		if err != nil {
			return err
		}
		if err := atomicfile.Write(manifest, b, privfs.FilePerm); err != nil {
			return err
		}
	}
	return nil
}

// visit bounds each file, skips links and stops at the consumer's limit.
func (s *Store) visit(ctx context.Context, fn func(string, *Memory) (bool, error)) error {
	if s.baseDir == "" {
		return errors.New("no private memory directory")
	}
	root, err := os.OpenRoot(s.baseDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".md") || name == "MEMORY.md" {
			continue
		}
		file, err := root.Open(name)
		if err != nil {
			continue
		}
		const maxSize = 256 << 10
		data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
		_ = file.Close()
		if err != nil || len(data) > maxSize {
			continue
		}
		m, err := ParseMemory(data)
		if err != nil || name != sanitizeFilename(m.Name)+".md" {
			continue
		}
		more, err := fn(name, m)
		if !more || err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Recall(ctx context.Context, query string) ([]*Memory, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || len(query) > 256 {
		return nil, errors.New("enter a memory query of 1 to 256 bytes")
	}
	var result []*Memory
	scanned := 0
	err := s.visit(ctx, func(_ string, m *Memory) (bool, error) {
		scanned++
		if strings.Contains(strings.ToLower(m.Name+"\n"+m.Description+"\n"+m.Content), query) {
			result = append(result, m)
		}
		return len(result) < 5 && scanned < 512, nil
	})
	return result, err
}
