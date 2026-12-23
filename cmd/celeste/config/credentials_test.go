package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

type faultStore struct {
	data       map[string]string
	fail       string
	sets, gets int
}

func (s *faultStore) Get(k string) (string, error) {
	s.gets++
	if s.fail == "get" {
		return "", errors.New("private-canary")
	}
	if s.fail == "mismatch" || s.fail == "mismatch-and-delete" {
		return "different-private-canary", nil
	}
	v, ok := s.data[k]
	if !ok {
		return "", secretstore.ErrNotFound
	}
	return v, nil
}
func (s *faultStore) Set(k, v string) error {
	s.sets++
	if s.fail == "set" || s.fail == "second" && s.sets == 2 || s.fail == "third" && s.sets == 3 {
		return errors.New("private-canary")
	}
	s.data[k] = v
	if s.fail == "partial" {
		return errors.New("private-canary")
	}
	return nil
}
func (s *faultStore) Delete(k string) error {
	if s.fail == "delete" || s.fail == "mismatch-and-delete" {
		return errors.New("private-canary")
	}
	delete(s.data, k)
	return nil
}
func credentialFixture(t *testing.T) (credentialManager, *faultStore) {
	t.Helper()
	stateHome(t)
	t.Setenv(EnvAPIKey, "")
	s := &faultStore{data: map[string]string{}}
	return credentialManager{s}, s
}
func readOwner(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	return b
}
func TestCredentialMigration(t *testing.T) {
	m, s := credentialFixture(t)
	_, main, secrets, skills := Paths()
	named := NamedConfigPath("work")
	for path, raw := range map[string]string{
		main:    `{"api_key":"private-old","xai_management_api_key":"private-xai","future":9007199254740997}`,
		secrets: `{"api_key":"private-effective"}`,
		named:   `{"api_key":"private-work","orchestrator":{"lanes":{"a/b":{"primary_api_key":"private-model","reviewer_api_key":"private-review","future":17}}}}`,
		skills:  `{"venice_api_key":"private-shared","twitch_client_secret":"private-twitch"}`,
	} {
		require.NoError(t, os.WriteFile(path, []byte(raw), 0644))
	}
	var log bytes.Buffer
	require.NoError(t, m.migrate(&log))
	require.NotContains(t, log.String(), "private-")
	require.Equal(t, 7, s.sets)
	require.NoError(t, m.migrate(&log))
	require.Equal(t, 7, s.sets)
	for _, p := range []string{main, named, secrets, skills} {
		b := readOwner(t, p)
		require.NotContains(t, string(b), "private-")
		require.Contains(t, string(b), "keychain:celeste-cli/")
		if runtime.GOOS != "windows" {
			require.Equal(t, os.FileMode(0600), permOf(t, p))
		}
	}
	require.Contains(t, string(readOwner(t, main)), "9007199254740997")
	require.NotContains(t, string(readOwner(t, main)), `"api_key"`)
	var cfg Config
	require.NoError(t, m.decode(named, readOwner(t, named), &cfg))
	require.Equal(t, "private-work", cfg.APIKey)
	require.Equal(t, "set (keychain)", cfg.CredentialStatus("api_key", cfg.APIKey))
	require.Equal(t, "private-review", cfg.Orchestrator.Lanes["a/b"].ReviewerAPIKey)
	var shared Config
	require.NoError(t, m.decode(skills, readOwner(t, skills), &shared))
	cfg.mergeCredentials(&shared)
	cfg.VeniceAPIKey = shared.VeniceAPIKey
	t.Setenv(EnvAPIKey, "private-env")
	ApplyEnvOverrides(&cfg)
	cfg.Model = "updated"
	b, err := json.Marshal(cfg.forSave())
	require.NoError(t, err)
	require.NoError(t, m.persist(named, &cfg, b, writePrivate))
	saved := string(readOwner(t, named))
	require.NotContains(t, saved, "private-")
	require.NotContains(t, saved, "venice_api_key")
	require.Contains(t, saved, "updated")
	require.Contains(t, saved, `"future": 17`)
	require.Equal(t, 7, s.sets)
	writes := s.gets
	require.Error(t, m.decode(NamedConfigPath("other"), readOwner(t, named), &Config{}))
	require.Equal(t, writes, s.gets)
}
func TestCredentialFailuresRetainOriginal(t *testing.T) {
	for _, fail := range []string{"set", "partial", "get", "mismatch", "second"} {
		t.Run(fail, func(t *testing.T) {
			m, s := credentialFixture(t)
			p := NamedConfigPath("work")
			orig := []byte(`{"api_key":"private-canary","xai_management_api_key":"private-value"}`)
			require.NoError(t, os.WriteFile(p, orig, 0600))
			s.fail = fail
			err := m.migrate(io.Discard)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private-")
			require.Equal(t, orig, readOwner(t, p))
			require.Empty(t, s.data, "uncommitted accounts must be deleted")
			s.fail = ""
			require.NoError(t, m.migrate(io.Discard))
			s.fail = "get"
			err = m.decode(p, readOwner(t, p), &Config{})
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private-")
		})
	}
}
func TestCredentialRotationAndDeletion(t *testing.T) {
	m, s := credentialFixture(t)
	p := NamedConfigPath("work")
	require.NoError(t, os.WriteFile(p, []byte(`{"api_key":"private-initial","extra":true}`), 0600))
	require.NoError(t, m.migrate(io.Discard))
	var c Config
	before := readOwner(t, p)
	require.NoError(t, m.decode(p, before, &c))
	c.APIKey = "private-new"
	b, err := json.Marshal(c)
	require.NoError(t, err)
	s.fail = "set"
	require.Error(t, m.persist(p, &c, b, writePrivate))
	require.Equal(t, before, readOwner(t, p))
	s.fail = ""
	require.NoError(t, m.persist(p, &c, b, writePrivate))
	require.Len(t, s.data, 1)
	require.Error(t, m.persist(p, &c, b, writePrivate), "stale writer must reload")
	require.Contains(t, string(readOwner(t, p)), "extra")
	require.NotContains(t, string(readOwner(t, p)), "private-")
	s.fail = "delete"
	require.Error(t, m.remove("work"))
	require.NoError(t, m.decode(p, readOwner(t, p), &c))
	require.Equal(t, "private-new", c.APIKey)
	s.fail = ""
	require.NoError(t, m.remove("work"))
	require.Empty(t, s.data)
	require.NotContains(t, string(readOwner(t, p)), "api_key")
}
func TestCredentialNoScopeRedirection(t *testing.T) {
	m, s := credentialFixture(t)
	p := NamedConfigPath("a")
	for _, field := range credentialFields {
		ref, key, err := secretstore.NewReference(filepath.Base(p), "", field)
		require.NoError(t, err)
		s.data[key] = "private-canary"
		wrong := "api_key"
		if field == wrong {
			wrong = "youtube_api_key"
		}
		err = m.decode(p, []byte(fmt.Sprintf(`{"%s":"%s"}`, wrong, ref)), &Config{})
		require.Error(t, err)
		require.False(t, strings.Contains(err.Error(), "private-"))
	}
	require.Zero(t, s.gets)
}

func TestCredentialMigrationRollbackOnlyCurrentOwner(t *testing.T) {
	m, s := credentialFixture(t)
	_, _, secrets, skills := Paths()
	require.NoError(t, os.WriteFile(secrets, []byte(`{"api_key":"first"}`), 0600))
	orig := []byte(`{"venice_api_key":"second","youtube_api_key":"third"}`)
	require.NoError(t, os.WriteFile(skills, orig, 0600))
	s.fail = "third"
	require.Error(t, m.migrate(io.Discard))
	require.Len(t, s.data, 1)
	var c Config
	require.NoError(t, m.decode(secrets, readOwner(t, secrets), &c))
	require.Equal(t, "first", c.APIKey)
	require.Equal(t, orig, readOwner(t, skills))
}

func TestCredentialPersistRollback(t *testing.T) {
	for _, fail := range []string{"second", "get", "mismatch", "read-only", "delete-after-commit", "mismatch-and-delete"} {
		t.Run(fail, func(t *testing.T) {
			m, s := credentialFixture(t)
			p := NamedConfigPath("work")
			require.NoError(t, os.WriteFile(p, []byte(`{"api_key":"original","youtube_api_key":"keep"}`), 0600))
			require.NoError(t, m.migrate(io.Discard))
			before := readOwner(t, p)
			var c Config
			require.NoError(t, m.decode(p, before, &c))
			c.APIKey = "changed"
			c.YouTubeAPIKey = "rotated"
			data, err := json.Marshal(&c)
			require.NoError(t, err)
			s.sets = 0
			s.fail = fail
			if fail == "read-only" {
				require.NoError(t, os.Chmod(p, 0400))
				t.Cleanup(func() { _ = os.Chmod(p, 0600) })
			}
			if fail == "delete-after-commit" {
				s.fail = "delete"
			}
			err = m.persist(p, &c, data, writePrivate)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private-canary")
			s.fail = ""
			var actual Config
			require.NoError(t, m.decode(p, readOwner(t, p), &actual))
			switch fail {
			case "delete-after-commit":
				require.Equal(t, "changed", actual.APIKey)
				require.Equal(t, "rotated", actual.YouTubeAPIKey)
			case "mismatch-and-delete":
				require.Contains(t, err.Error(), "manual removal")
				require.Equal(t, before, readOwner(t, p))
			default:
				require.Equal(t, before, readOwner(t, p))
				require.Len(t, s.data, 2)
				require.Equal(t, "original", actual.APIKey)
				require.Equal(t, "keep", actual.YouTubeAPIKey)
			}
		})
	}
}

func TestCredentialDefaultAPIRotation(t *testing.T) {
	for _, legacy := range []string{"absent", "empty", "effective"} {
		t.Run(legacy, func(t *testing.T) {
			m, s := credentialFixture(t)
			_, main, secrets, _ := Paths()
			require.NoError(t, os.WriteFile(main, []byte(`{"api_key":"old"}`), 0600))
			if legacy != "absent" {
				old := ""
				if legacy == "effective" {
					old = "wins"
				}
				require.NoError(t, os.WriteFile(secrets, []byte(fmt.Sprintf(`{"api_key":%q}`, old)), 0600))
			}
			require.NoError(t, m.migrate(io.Discard))
			var c Config
			require.NoError(t, m.decode(main, readOwner(t, main), &c))
			if legacy != "absent" {
				var other Config
				require.NoError(t, m.decode(secrets, readOwner(t, secrets), &other))
				c.mergeCredentials(&other)
				if other.APIKey != "" {
					c.APIKey = other.APIKey
				}
			}
			c.APIKey = "rotated"
			for _, p := range []string{main, secrets} {
				data, err := json.Marshal(&c)
				if p == secrets {
					data, err = json.Marshal(&Config{APIKey: c.APIKey})
				}
				require.NoError(t, err)
				require.NoError(t, m.persist(p, &c, data, writePrivate))
			}
			require.Len(t, s.data, 1, "only the original owning file should receive the new key")
			dest := main
			if legacy == "effective" {
				dest = secrets
			}
			var result Config
			require.NoError(t, m.decode(dest, readOwner(t, dest), &result))
			require.Equal(t, "rotated", result.APIKey)
		})
	}
}
