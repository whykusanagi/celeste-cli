package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgyCommand(t *testing.T) {
	args := []string{"serve", "--workspace", "/tmp/it's $(date) ★"}
	line, err := agyCommand("/bin/Celeste dev", args, false)
	require.NoError(t, err)
	require.Equal(t, `agy mcp add celeste '/bin/Celeste dev' 'serve' '--workspace' '/tmp/it'\''s $(date) ★'`, line)
	line, err = agyCommand(`C:\Celeste dev\celeste.exe`, args, true)
	require.NoError(t, err)
	require.Equal(t, `agy mcp add celeste 'C:\Celeste dev\celeste.exe' 'serve' '--workspace' '/tmp/it''s $(date) ★'`, line)
	for _, unsafe := range []string{"two\nlines", "\x1b[2J", "\u202eexe", "a’b"} {
		_, err = agyCommand("celeste", []string{"serve", "--workspace", unsafe}, true)
		require.Error(t, err)
	}
}
