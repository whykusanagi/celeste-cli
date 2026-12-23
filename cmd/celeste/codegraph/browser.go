package codegraph

import (
	"context"
	"errors"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

// FileSummary holds just the aggregates needed by the file picker.
// Edge degrees match FindAllFunctionsWithEdges, including references.
type FileSummary struct {
	File, Language, Resolution, Hash string
	In, Out, Count                   int
	Kinds                            map[string]int
}

func (s *Store) FileSummaries(ctx context.Context) ([]FileSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
 WITH counts AS (
   SELECT s.file, s.kind, COUNT(*) AS n,
     SUM(CASE WHEN s.kind IN ('method','function') THEN (SELECT COUNT(*) FROM edges WHERE target_id=s.id) ELSE 0 END) AS incoming,
     SUM(CASE WHEN s.kind IN ('method','function') THEN (SELECT COUNT(*) FROM edges WHERE source_id=s.id) ELSE 0 END) AS outgoing
   FROM symbols s GROUP BY s.kind, s.file
 )
 SELECT c.file, f.language, COALESCE(f.resolution,''), f.content_hash, c.kind, c.n, c.incoming, c.outgoing
 FROM counts c JOIN files f ON f.path=c.file ORDER BY c.file, c.kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileSummary
	for rows.Next() {
		var f FileSummary
		var kind string
		if err := rows.Scan(&f.File, &f.Language, &f.Resolution, &f.Hash, &kind, &f.Count, &f.In, &f.Out); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].File != f.File {
			f.Kinds = map[string]int{kind: f.Count}
			out = append(out, f)
		} else {
			x := &out[len(out)-1]
			x.In += f.In
			x.Out += f.Out
			x.Count += f.Count
			x.Kinds[kind] = f.Count
		}
	}
	return out, rows.Err()
}

// CallLink identifies a source or target without collapsing duplicate names.
// A file map aggregates distinct symbol-to-symbol calls by neighboring file.
type CallLink struct {
	File, Name, QualName string
	Kind                 SymbolKind
	ID                   int64
	Line, Count          int
	Incoming, Test       bool
}

// Calls returns both sides of a symbol by ID. With a zero ID, return
// cross-file calls for the entire file. References are not invocations.
func (s *Store) Calls(ctx context.Context, file string, id int64) ([]CallLink, error) {
	query := `SELECT b.file,b.name,b.id,b.line,1,0,b.kind,COALESCE(b.qual_name,'') FROM symbols a
 JOIN edges e ON e.source_id=a.id JOIN symbols b ON b.id=e.target_id
 WHERE e.kind='calls' AND a.file=? AND a.id=?
 UNION ALL SELECT a.file,a.name,a.id,a.line,1,1,a.kind,COALESCE(a.qual_name,'') FROM symbols b
 JOIN edges e ON e.target_id=b.id JOIN symbols a ON a.id=e.source_id
 WHERE e.kind='calls' AND b.file=? AND b.id=?
 ORDER BY 6 DESC,1,4,2,3`
	args := []any{file, id, file, id}
	if id == 0 {
		query = `SELECT b.file,'',0,0,COUNT(*),0,'','' FROM symbols a
 JOIN edges e ON e.source_id=a.id JOIN symbols b ON b.id=e.target_id
 WHERE e.kind='calls' AND a.file=? AND a.file<>b.file GROUP BY b.file
 UNION ALL SELECT a.file,'',0,0,COUNT(*),1,'','' FROM symbols b
 JOIN edges e ON e.target_id=b.id JOIN symbols a ON a.id=e.source_id
 WHERE e.kind='calls' AND b.file=? AND a.file<>b.file GROUP BY a.file
 ORDER BY 6 DESC,5 DESC,1`
		args = []any{file, file}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CallLink
	for rows.Next() {
		var x CallLink
		if err := rows.Scan(&x.File, &x.Name, &x.ID, &x.Line, &x.Count, &x.Incoming, &x.Kind, &x.QualName); err != nil {
			return nil, err
		}
		x.Test = isTestFilePath(x.File)
		out = append(out, x)
	}
	return out, rows.Err()
}

// SourceLines refuses stale locations and reads through a fresh confined
// root. The update pass can be using and closing its own root concurrently.
func (idx *Indexer) SourceLines(file, hash string) ([]string, error) {
	root, err := realroot.Open(idx.realWorkspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := readInLimit(root, file, 4<<20)
	if err != nil {
		return nil, err
	}
	if len(data) > 4<<20 {
		return nil, errors.New("source exceeds the 4 MiB preview limit")
	}
	if hash == "" || contentHash(data) != hash {
		return nil, errors.New("source changed since indexing; run /index update")
	}
	return strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), nil
}

type progressKey struct{}

// WithProgress attaches a synchronous phase observer to a single index run.
// Observers must not block or call the indexer.
func WithProgress(ctx context.Context, report func(string)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}
func reportProgress(ctx context.Context, phase string) {
	if report, ok := ctx.Value(progressKey{}).(func(string)); ok && report != nil {
		report(phase)
	}
}
