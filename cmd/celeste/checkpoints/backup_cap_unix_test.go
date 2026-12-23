//go:build unix

package checkpoints

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A file over maxBackupBytes is not read into memory for a backup: the
// checkpoint records it as not backed up, the write goes ahead, and undo
// leaves the file as it is and returns the entry so the caller can say so
// (Aikido 806869835).
func TestCheckpointDoesNotBackUpAnOversizedFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a write-only file")
	}
	sm, dir := store(t)
	big := filepath.Join(dir, "big.bin")
	f, err := os.Create(big)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(16<<20+1)) // sparse
	require.NoError(t, f.Close())
	// Write-only: a checkpoint that read the file would fail.
	require.NoError(t, os.Chmod(big, 0o200))

	c, err := sm.Checkpoint(big, "call_1")
	require.NoError(t, err)
	e := c.Entry()
	assert.Empty(t, e.Backup)
	assert.Equal(t, int64(16<<20+1), e.NotBackedUp)
	assert.Empty(t, backups(t, sm.Dir()))

	require.NoError(t, os.Chmod(big, 0o644))
	fh, err := os.OpenFile(big, os.O_WRONLY|os.O_APPEND, 0)
	require.NoError(t, err)
	_, err = fh.WriteString("x")
	require.NoError(t, err)
	require.NoError(t, fh.Close())
	require.NoError(t, c.Commit())

	got, err := sm.Revert(big)
	require.NoError(t, err)
	assert.Equal(t, int64(16<<20+1), got.NotBackedUp)
	info, err := os.Stat(big)
	require.NoError(t, err, "undo deleted a file it could not restore")
	assert.Equal(t, int64(16<<20+2), info.Size())
	assert.Empty(t, sm.Entries())
}
