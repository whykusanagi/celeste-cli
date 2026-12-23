package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentialStartupSkipsUnrelatedInvalidProfiles(t *testing.T) {
	for name, raw := range map[string]string{
		"syntax":    `{"api_key":"private-value",`,
		"field":     `{"api_key":"private-value","youtube_api_key":false}`,
		"policy":    `{"api_key":"private-value","secret_store":"file"}`,
		"reference": `{"api_key":"private-value","youtube_api_key":"keychain:elsewhere"}`,
	} {
		t.Run(name, func(t *testing.T) {
			m, s := credentialFixture(t)
			bad, good := NamedConfigPath("a"), NamedConfigPath("b")
			require.NoError(t, os.WriteFile(bad, []byte(raw), 0600))
			require.NoError(t, os.WriteFile(good, []byte(`{"api_key":"private-working"}`), 0600))
			var out bytes.Buffer
			p := credentialStartup{defaultAuto: true}
			require.NoError(t, p.prepare(m, &out, func() bool { return false }))
			require.Equal(t, 1, s.sets)
			require.Contains(t, out.String(), "invalid named profile")
			require.NotContains(t, out.String(), "private-")
			require.Equal(t, raw, string(readOwner(t, bad)))
			var cfg Config
			require.NoError(t, m.decode(good, readOwner(t, good), &cfg))
			require.Equal(t, "private-working", cfg.APIKey)
			require.Error(t, m.decode(bad, readOwner(t, bad), &Config{}))
			require.Error(t, m.migrate(io.Discard), "explicit migration must report invalid owners")
		})
	}
}

func TestCredentialStartupNoSecretNoProbe(t *testing.T) {
	m, s := credentialFixture(t)
	t.Setenv(EnvAPIKey, "environment-only")
	_, main, _, _ := Paths()
	p := credentialStartup{defaultAuto: true}
	calls := 0
	absent := func() bool { calls++; return true }
	var out bytes.Buffer
	require.NoError(t, p.prepare(m, &out, absent))
	require.Zero(t, calls)
	require.Empty(t, out.String())
	require.NoFileExists(t, main)
	require.True(t, p.auto, "first write must still apply the automatic policy")
	require.True(t, p.missingService(&out, absent))
	require.True(t, p.missingService(&out, absent))
	require.Equal(t, 1, calls)
	require.Equal(t, 1, bytes.Count(out.Bytes(), []byte("unavailable")))
	require.Zero(t, s.sets)
	require.Zero(t, s.gets)
}

func TestCredentialStartupAmbiguousPolicy(t *testing.T) {
	for _, raw := range []string{
		`{"SECRET_STORE":"file","api_key":"private-value"}`,
		`{"Secret_Store":"file","secret_store":"auto","api_key":"private-value"}`,
		`{"secret_store":null,"api_key":"private-value"}`,
	} {
		m, s := credentialFixture(t)
		_, main, _, _ := Paths()
		require.NoError(t, os.WriteFile(main, []byte(raw), 0600))
		p := credentialStartup{defaultAuto: true}
		err := p.prepare(m, io.Discard, func() bool { return false })
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private-value")
		require.Equal(t, raw, string(readOwner(t, main)))
		require.Zero(t, s.sets)
	}
}

func TestCredentialFileModeClone(t *testing.T) {
	m, s := credentialFixture(t)
	_, main, _, _ := Paths()
	named := NamedConfigPath("duplicate")
	require.NoError(t, os.WriteFile(main, []byte(`{"secret_store":"file","api_key":"private-original"}`), 0600))
	var c Config
	require.NoError(t, m.decode(main, readOwner(t, main), &c))
	b, err := json.Marshal(c)
	require.NoError(t, err)
	require.NoError(t, m.persist(named, &c, b, writePrivate))
	require.NotContains(t, string(readOwner(t, named)), "secret_store")
	var cloned Config
	require.NoError(t, m.decode(named, readOwner(t, named), &cloned))
	require.Equal(t, "private-original", cloned.APIKey)
	require.Contains(t, string(readOwner(t, main)), `"secret_store":"file"`)
	require.Zero(t, s.sets)
}

func TestCredentialMixedFileMode(t *testing.T) {
	m, s := credentialFixture(t)
	_, main, _, _ := Paths()
	require.NoError(t, os.WriteFile(main, []byte(`{"api_key":"private-in-store"}`), 0600))
	require.NoError(t, m.migrate(io.Discard))
	raw := bytes.Replace(readOwner(t, main), []byte(`"auto"`), []byte(`"file"`), 1)
	require.NoError(t, os.WriteFile(main, raw, 0600))
	var c Config
	require.NoError(t, m.decode(main, raw, &c))
	save := func() error {
		b, err := json.Marshal(c)
		require.NoError(t, err)
		return m.persist(main, &c, b, writePrivate)
	}
	c.YouTubeAPIKey = c.APIKey
	require.Error(t, save(), "no export of a resolved credential into a different field")
	c.YouTubeAPIKey = "private-new-file"
	require.NoError(t, save())
	saved := readOwner(t, main)
	require.Contains(t, string(saved), "private-new-file")
	require.NotContains(t, string(saved), "private-in-store")
	require.Contains(t, string(saved), "keychain:celeste-cli/")
	require.Equal(t, 1, s.sets)
	var reloaded Config
	require.NoError(t, m.decode(main, saved, &reloaded))
	c = reloaded
	c.APIKey = "private-change"
	require.Error(t, save(), "refuse replacing an existing protected key in file mode")
	require.Equal(t, saved, readOwner(t, main))
}
