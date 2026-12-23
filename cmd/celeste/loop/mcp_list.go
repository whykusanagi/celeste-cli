package loop

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// List filters are optional and cumulative. Keep these constraints local to
// the current request. Never remove filters from an actual tool invocation:
// that could disclose more records than the user asked for.
type listCheck struct {
	exact map[string]string
	empty map[string]string
}

const listAdvice = "Use only filters requested for this lookup. Omit unspecified fields, including dates and status. For readback reuse the original selectors, not attributes from a write. "

// Only simple MCP list schemas with multiple optional fields. Do not project
// required fields, unions, dependencies or schemas for mutation tools.
func listProperties(d tui.SkillDefinition) map[string]any {
	server, tool, ok := strings.Cut(strings.TrimPrefix(d.Name, "mcp__"), "__")
	if !strings.HasPrefix(d.Name, "mcp__") || !ok || server == "" || !(strings.HasSuffix(tool, "_list") || strings.HasPrefix(tool, "list_")) {
		return nil
	}
	for k, v := range d.Parameters {
		switch k {
		case "properties", "additionalProperties", "$schema", "title", "description":
		case "type":
			if v != "object" {
				return nil
			}
		case "required":
			if fields, ok := v.([]any); !ok || len(fields) > 0 {
				return nil
			}
		default:
			return nil
		}
	}
	props, _ := d.Parameters["properties"].(map[string]any)
	if len(props) < 2 {
		return nil
	}
	return props
}

// Recognize a narrow, explicit instruction, e.g. "use mcp__x__tasks_list
// with exactly this JSON object {...}". Ambiguous multi-object
// prompts and tool output cannot supply filter values.
var exactObject = regexp.MustCompile("(?i)\\bexactly(?: this)?(?: JSON)?(?: (?:object|arguments|filters))?[: \\t\\r\\n`]*$")

func exactListFilters(text, name string, props map[string]any) map[string]string {
	prefix, rest, ok := strings.Cut(text, "{")
	if !ok || strings.Contains(rest, "{") || strings.Count(rest, "}") != 1 {
		return nil
	}
	_, after, ok := strings.Cut(prefix, name)
	if !ok || len(after) > 100 || strings.Contains(after, "mcp__") || !exactObject.MatchString(after) {
		return nil
	}
	raw, _, _ := strings.Cut(rest, "}")
	filters := stringFilters("{" + raw + "}")
	for k := range filters {
		field, _ := props[k].(map[string]any)
		if field["type"] != "string" {
			return nil
		}
	}
	return filters
}

func stringFilters(raw string) map[string]string {
	var fields map[string]any
	if len(raw) > 8192 || json.Unmarshal([]byte(raw), &fields) != nil || len(fields) == 0 {
		return nil
	}
	filters := make(map[string]string, len(fields))
	for key, value := range fields {
		s, ok := value.(string)
		if !ok {
			return nil
		}
		filters[key] = s
	}
	return filters
}

// Only the immediately preceding single call qualifies. An intervening write,
// user message, page token, error or ambiguous batch invalidates the inference.
func emptyListFilters(msgs []Message, name string) map[string]string {
	if len(msgs) < 2 {
		return nil
	}
	a, t := msgs[len(msgs)-2], msgs[len(msgs)-1]
	if t.Role != "tool" || t.Name != name || a.Role != "assistant" || len(a.ToolCalls) != 1 ||
		a.ToolCalls[0].Name != name || a.ToolCalls[0].ID != t.ToolCallID || len(t.Content) > 4096 {
		return nil
	}
	var body map[string]any
	if json.Unmarshal([]byte(t.Content), &body) != nil || len(body) != 2 || body["count"] != float64(0) {
		return nil
	}
	for _, v := range body {
		if rows, ok := v.([]any); ok && len(rows) == 0 {
			filters := stringFilters(a.ToolCalls[0].Arguments)
			if len(filters) >= 2 {
				return filters
			}
		}
	}
	return nil
}

// The client may share its catalog between turns. Clone only the model-facing
// view; approval, audit history and the MCP server all see the original call.
func listOffers(msgs []Message, defs []tui.SkillDefinition, guardEnabled bool) ([]tui.SkillDefinition, map[string]listCheck) {
	var checks map[string]listCheck
	var user string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			user = msgs[i].Content
			break
		}
	}
	for i, d := range defs {
		props := listProperties(d)
		if props == nil {
			continue
		}
		if checks == nil {
			checks = make(map[string]listCheck)
			defs = slices.Clone(defs)
		}
		check := listCheck{exact: exactListFilters(user, d.Name, props)}
		if guardEnabled {
			check.empty = emptyListFilters(msgs, d.Name)
		}
		d.Description = listAdvice + d.Description
		if check.exact != nil {
			allowed := make(map[string]any, len(check.exact))
			for k := range check.exact {
				allowed[k] = props[k]
			}
			d.Parameters = maps.Clone(d.Parameters)
			d.Parameters["properties"] = allowed
			d.Parameters["required"] = slices.Sorted(maps.Keys(allowed))
			d.Parameters["additionalProperties"] = false
		}
		if check.empty != nil {
			d.Description = "Last lookup returned zero. Do not repeat it. Check for extra filters. Keep all user constraints or report no matches. " + d.Description
		}
		checks[d.Name] = check
		defs[i] = d
	}
	return defs, checks
}

func (check listCheck) refusal(input map[string]any, single bool) string {
	if check.exact == nil && check.empty == nil {
		return ""
	}
	matches := func(filters map[string]string) bool {
		if len(input) != len(filters) {
			return false
		}
		for k, v := range filters {
			if input[k] != v {
				return false
			}
		}
		return true
	}
	if check.exact != nil && !matches(check.exact) {
		return "Not run. Use the user's exact list arguments, including all and only the supplied keys and values."
	}
	if single && check.empty != nil && matches(check.empty) {
		return "Not run. This same filtered lookup just returned zero rows. Remove only filters you inferred, preserve the requested scope, or report no matches."
	}
	return ""
}
