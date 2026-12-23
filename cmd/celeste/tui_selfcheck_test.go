package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTUISelfCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, plain := range []string{"", "1"} {
		t.Setenv("NO_COLOR", plain)
		t.Setenv("CELESTE_ASCII", plain)
		r := &fakeRunner{}
		var out, stderr bytes.Buffer
		code := run([]string{"tui", "selfcheck", "--json"}, r, &out, &stderr)
		require.Empty(t, stderr.String())
		require.Empty(t, r.lastCall)
		require.Equal(t, 0, code, out.String())
		var report struct {
			Schema  int
			Version string
			Passed  bool
			Checks  []struct {
				Name   string
				Passed bool
			}
		}
		require.NoError(t, json.Unmarshal(out.Bytes(), &report))
		require.Equal(t, 1, report.Schema)
		require.True(t, report.Passed)
		require.Equal(t, Version, report.Version)
		names := make([]string, 0, len(report.Checks))
		for _, c := range report.Checks {
			require.True(t, c.Passed, c.Name)
			names = append(names, c.Name)
		}
		require.ElementsMatch(t, []string{
			"paste_bracketed", "paste_f6", "image_preview_remove", "image_paste",
			"held_image_escape", "paste_review_keys", "selector_escape",
			"review_resize_focus", "approval_paste_guard", "shell_timeout_draft",
		}, names)
		out.Reset()
		require.Equal(t, 2, run([]string{"tui", "selfcheck", "--bad"}, r, &out, &stderr))
		require.Empty(t, out.String())
		require.Empty(t, r.lastCall)
	}
}
