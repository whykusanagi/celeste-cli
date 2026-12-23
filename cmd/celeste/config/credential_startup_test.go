package config

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentialStartup(t *testing.T) {
	for _, tc := range []struct {
		name, policy                       string
		defaultAuto, missing, active, warn bool
	}{
		{"preview", "{}", false, false, false, false},
		{"installed", "{}", true, false, true, false},
		{"configured", `{"secret_store":"auto"}`, false, false, true, false},
		{"opt-out", `{"secret_store":"file"}`, true, false, false, false},
		{"headless", "{}", true, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := credentialFixture(t)
			_, main, _, _ := Paths()
			named := NamedConfigPath("synthetic")
			require.NoError(t, os.WriteFile(main, []byte(tc.policy), 0600))
			require.NoError(t, os.WriteFile(named, []byte(`{"api_key":"fake-credential","future":12}`), 0600))
			var out bytes.Buffer
			p := credentialStartup{defaultAuto: tc.defaultAuto}
			require.NoError(t, p.prepare(m, &out, func() bool { return tc.missing }))
			require.Equal(t, tc.active, p.auto)
			require.Equal(t, tc.warn, bytes.Contains(out.Bytes(), []byte("unavailable")))
			require.NotContains(t, out.String(), "fake-credential")
			if tc.active {
				require.Equal(t, 1, s.sets)
				require.NotContains(t, string(readOwner(t, named)), "fake-credential")
				require.Contains(t, string(readOwner(t, named)), "future")
				first := s.gets
				require.NoError(t, p.prepare(m, &out, func() bool { return false }))
				require.Equal(t, 1, s.sets)
				require.Equal(t, first, s.gets)
			} else {
				require.Zero(t, s.sets)
				require.Contains(t, string(readOwner(t, named)), "fake-credential")
			}
		})
	}
}

func TestCredentialStartupLockedStore(t *testing.T) {
	m, s := credentialFixture(t)
	_, main, _, _ := Paths()
	original := []byte(`{"api_key":"synthetic-locked"}`)
	require.NoError(t, os.WriteFile(main, original, 0600))
	s.fail = "set"
	p := credentialStartup{defaultAuto: true}
	var out bytes.Buffer
	err := p.prepare(m, &out, func() bool { return false })
	require.Error(t, err)
	require.NotContains(t, err.Error(), "synthetic-locked")
	require.Empty(t, out.String())
	require.Equal(t, original, readOwner(t, main))
	require.Empty(t, s.data)
}
