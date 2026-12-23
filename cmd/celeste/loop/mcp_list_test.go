package loop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

const (
	testList    = "mcp__demo__tasks_list"
	wanted      = `{"repo":"example","tag":"smoke"}`
	dated       = `{"repo":"example","tag":"smoke","due_date":"2026-12-21"}`
	reordered   = `{ "due_date":"2026-12-21", "tag":"smoke", "repo":"example" }`
	exactPrompt = "Use " + testList + " with exactly this JSON object " + wanted
)

type listFixture struct{ *fakeTool }

func (*listFixture) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"repo":{"type":"string"},"tag":{"type":"string"},"due_date":{"type":"string"}}}`)
}

func runList(t *testing.T, prompt string, args ...string) ([]Message, []string, *fakeprovider.Server, Result) {
	t.Helper()
	hermetic(t)
	var invoked []string
	tool := &listFixture{&fakeTool{name: testList, readOnly: true, run: func(_ context.Context, in map[string]any) (tools.ToolResult, error) {
		invoked = append(invoked, toJSON(in))
		if in["due_date"] != nil {
			return tools.ToolResult{Content: `{"count":0,"tasks":[]}`}, nil
		}
		return tools.ToolResult{Content: `{"count":2,"tasks":[{},{}]}`}, nil
	}}}
	var turns []fakeprovider.Turn
	for i, a := range args {
		turns = append(turns, fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: string(rune('a' + i)), Name: testList, Args: a}}})
	}
	srv := fakeprovider.NewOpenAI(t, append(turns, fakeprovider.Turn{Text: "done"})...)
	reg := newRegistry(tool)
	l := &Loop{Client: newClient(srv, reg), Tools: reg, Limits: DefaultLimits(), SpillDir: t.TempDir()}
	msgs, res, err := l.Run(t.Context(), userMsg(prompt))
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range msgs {
		if m.Role == "tool" && msgs[i-1].ToolCalls[0].ID != m.ToolCallID {
			t.Fatalf("unpaired reply %d", i)
		}
	}
	return msgs, invoked, srv, res
}

func TestMCPListEmptyRecovery(t *testing.T) {
	msgs, got, srv, res := runList(t, "Find tasks by repo and tag", dated, reordered, wanted)
	if res.StopReason != StopDone || len(got) != 2 || got[0] != toJSON(stringFilters(dated)) || got[1] != wanted {
		t.Fatalf("calls %v, stop %v", got, res.StopReason)
	}
	if !strings.Contains(msgs[4].Content, "zero rows") || !strings.Contains(toJSON(srv.Requests()[1].Body["tools"]), "Last lookup returned zero") {
		t.Fatal("missing empty-result feedback")
	}
	_, got, _, res = runList(t, "Find tasks due on 2026-12-21", dated, reordered, dated)
	if len(got) != 1 || res.StopReason != StopIdentical {
		t.Fatalf("identical calls %v, stop %v", got, res.StopReason)
	}
}

func TestMCPListExact(t *testing.T) {
	msgs, got, srv, res := runList(t, exactPrompt, dated, `{"repo":"example","tag":"other"}`, wanted)
	if res.StopReason != StopDone || len(got) != 1 || got[0] != wanted || !strings.Contains(msgs[2].Content, "exact list") || !strings.Contains(msgs[4].Content, "exact list") {
		t.Fatalf("calls %v, stop %v", got, res.StopReason)
	}
	if strings.Contains(toJSON(srv.Requests()[0].Body["tools"]), "due_date") {
		t.Fatal("extra filter still offered")
	}
}

func TestMCPListScope(t *testing.T) {
	var p map[string]any
	if err := json.Unmarshal((&listFixture{}).Parameters(), &p); err != nil {
		t.Fatal(err)
	}
	defs := []tui.SkillDefinition{{Name: testList, Parameters: p}}
	before := toJSON(defs)
	narrowed, _ := listOffers(userMsg(exactPrompt), defs, true)
	if before != toJSON(defs) || strings.Contains(toJSON(narrowed), "due_date") {
		t.Fatal("shared schema changed or projection failed")
	}
	for _, s := range []string{"list with exactly " + wanted, exactPrompt + " and " + dated, "use " + testList + " exactly " + `{"unknown":"x"}`, "use " + testList + " exactly " + `{"repo":1}`} {
		_, c := listOffers(userMsg(s), defs, true)
		if c[testList].exact != nil {
			t.Errorf("unexpected constraint for %q", s)
		}
	}
	for _, n := range []string{"tasks_list", "mcp__list_server__tasks_update", "mcp__demo__tasks_create"} {
		if listProperties(tui.SkillDefinition{Name: n, Parameters: p}) != nil {
			t.Error(n)
		}
	}
	p["required"] = []any{"repo"}
	if listProperties(defs[0]) != nil {
		t.Fatal("required selector projected away")
	}
}

func TestMCPListNoStaleRefusals(t *testing.T) {
	msgs, _, _, _ := runList(t, "check due date", dated)
	hist := msgs[:3]
	defs := []tui.SkillDefinition{{Name: testList, Parameters: map[string]any{"type": "object", "properties": map[string]any{"repo": nil, "tag": nil}}}}
	_, checks := listOffers(hist, defs, false)
	if checks[testList].empty != nil {
		t.Fatal("disabled guard fired")
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(dated), &input); err != nil {
		t.Fatal(err)
	}
	if (listCheck{empty: stringFilters(dated)}).refusal(input, false) != "" {
		t.Fatal("batch suppressed")
	}
	if emptyListFilters(append(hist, Message{Role: "user", Content: "check again"}), testList) != nil {
		t.Fatal("stale guard")
	}
	for _, body := range []string{`{"count":0,"tasks":[],"cursor":"next"}`, `{"error":true,"count":0,"tasks":[]}`, `{"count":1,"tasks":[{}]}`} {
		hist[2].Content = body
		if emptyListFilters(hist, testList) != nil {
			t.Fatal(body)
		}
	}
}
