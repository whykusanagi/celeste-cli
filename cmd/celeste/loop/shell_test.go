package loop

import (
	"strings"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

func TestSessionShellUnavailable(t *testing.T) {
	setupHome(t)
	for _, name := range []string{"not-an-interpreter", "none"} {
		cfg := testCfg()
		cfg.Shell = name
		e, w := setupWithCfg(t, ModeChat, cfg, t.TempDir())
		if _, ok := e.Registry.Get("bash"); ok {
			t.Fatal("advertised missing shell")
		}
		if _, ok := e.Registry.Get("read_file"); !ok {
			t.Fatal("lost file tools")
		}
		want := 1
		if name == "none" {
			want = 0
		}
		if n := strings.Count(w.all(), "Commands and shell checks are unavailable"); n != want {
			t.Fatalf("%d warnings, expected %d: %s", n, want, w.all())
		}
	}
}

func TestSessionShellDescribesInterpreter(t *testing.T) {
	setupHome(t)
	e, _ := setupWithCfg(t, ModeChat, testCfg(), t.TempDir())
	tool, ok := e.Registry.Get("bash")
	if !e.Shell.Ready() || !ok || !strings.Contains(tool.Description(), e.Shell.Dialect) {
		t.Fatal("no session dialect in tool schema")
	}
	child, err := e.Nested(NestedOptions{Workspace: e.Workspace})
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	if child.Shell.Path != e.Shell.Path {
		t.Fatal("nested interpreter changed")
	}
}

func TestSessionShellRefresh(t *testing.T) {
	setupHome(t)
	cfg := testCfg()
	cfg.Shell = "missing"
	e, _ := setupWithCfg(t, ModeChat, cfg, t.TempDir())
	choices := shellrun.Choices(e.Workspace)
	if len(choices) == 0 {
		t.Fatal("no shells")
	}
	s := choices[0]
	if err := e.SwitchShell(s); err != nil {
		t.Fatal(err)
	}
	tool, ok := e.Registry.Get("bash")
	if !ok || !strings.Contains(tool.Description(), s.Dialect) {
		t.Fatal("missing updated schema")
	}
	asked := false
	e.Registry.SetPromptFunc(func(req tools.PermissionRequest) tools.PermissionResponse {
		asked = req.Forced
		return tools.PermissionResponse{Decision: "deny"}
	})
	result, err := e.Registry.Execute(t.Context(), "bash", map[string]any{"command": "echo hello"})
	if err != nil || !result.Error || !asked {
		t.Fatalf("old approval reused: %+v %v", result, err)
	}
	child, err := e.Nested(NestedOptions{Workspace: e.Workspace})
	if err != nil {
		t.Fatal(err)
	}
	if child.Shell.Source != "session" || e.SwitchShell(s) == nil {
		t.Error("nested switch guard")
	}
	child.Close()
	s.Path += ".missing"
	if e.SwitchShell(s) == nil {
		t.Fatal("stale executable accepted")
	}
	e.Shell.State = "disabled"
	if e.SwitchShell(choices[0]) == nil {
		t.Fatal("disabled shell enabled")
	}
}

func TestDeferredChatShellRegistration(t *testing.T) {
	setupHome(t)
	for _, override := range []string{"auto", "none"} {
		cfg := testCfg()
		cfg.ShellOverride = override
		e, err := Setup(ModeChat, cfg, t.TempDir(), SetupOptions{DeferShell: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		if _, ok := e.Registry.Get("bash"); ok {
			t.Fatal("premature shell tool")
		}
		if _, ok := e.Registry.Get("read_file"); !ok {
			t.Fatal("file tools must work during discovery")
		}
		if override == "none" {
			if e.Shell.State != "disabled" {
				t.Fatal("disabled shell queued a probe")
			}
			continue
		}
		if e.Shell.State != "checking" {
			t.Fatal(e.Shell)
		}
		s := shellrun.Discover(e.Workspace, "", override)
		if err := e.SwitchShell(s); err != nil {
			t.Fatal(err)
		}
		if _, ok := e.Registry.Get("bash"); !ok || e.Shell.Source != "auto" {
			t.Fatalf("missing initial binding: %+v", e.Shell)
		}
	}
}
