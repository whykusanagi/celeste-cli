package personakey

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts/personacrypt"
)

type fixtureStore struct {
	account, value, fault string
	sets, gets            int
}

func (s *fixtureStore) Set(a, v string) error {
	s.sets++
	s.account = a
	s.value = v
	if s.fault == "write" {
		return errors.New("private-backend-error")
	}
	return nil
}
func (s *fixtureStore) Get(a string) (string, error) {
	s.gets++
	if s.account != a || s.fault == "locked" {
		return "", secretstore.ErrUnavailable
	}
	if s.fault == "replaced" {
		return strings.Repeat("0", 64), nil
	}
	return s.value, nil
}
func (s *fixtureStore) Delete(a string) error {
	if a != s.account {
		return secretstore.ErrNotFound
	}
	s.account = ""
	s.value = ""
	return nil
}

func TestPersonaKeychainImport(t *testing.T) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	data := hex.EncodeToString(key)
	id := personacrypt.KeyID(key)
	for _, fault := range []string{"write", "locked", "replaced", ""} {
		t.Run("store-"+fault, func(t *testing.T) {
			store := &fixtureStore{fault: fault}
			path := filepath.Join(t.TempDir(), owner)
			require.NoError(t, os.WriteFile(path, []byte(data), 0600))
			require.Error(t, migrate(store, path, "unmatched"))
			require.Zero(t, store.sets)
			err := migrate(store, path, id)
			current, readErr := raw(path)
			require.NoError(t, readErr)
			if fault != "" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "private-backend-error")
				require.True(t, current == data && store.value == "")
				return
			}
			require.NoError(t, err)
			require.False(t, strings.Contains(current, data))
			require.NoError(t, migrate(store, path, id))
			require.Equal(t, 1, store.sets)
			store.fault = "locked"
			require.Error(t, migrate(store, path, id))
			store.fault = "replaced"
			_, err = resolve(store, current)
			require.Error(t, err)
			prior := store.gets
			other, _, err := secretstore.NewReference("config.json", "", "api_key")
			require.NoError(t, err)
			_, err = resolve(store, other+"\n"+id)
			require.Error(t, err)
			require.Equal(t, prior, store.gets)
		})
	}
}
