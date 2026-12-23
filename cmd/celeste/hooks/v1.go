package hooks

import "strings"

// Protocol v1 helpers: grimoire "## Hooks" commands may use {{workspace}},
// {{tool}}, {{path}} and {{command}}.

// templateEnv maps each v1 placeholder to the environment variable hookEnv
// sets to the same value.
var templateEnv = map[string]string{
	"workspace": "CELESTE_WORKSPACE",
	"tool":      "CELESTE_TOOL_NAME",
	"path":      "CELESTE_TOOL_PATH",
	"command":   "CELESTE_TOOL_COMMAND",
}

// expandTemplateVars replaces each placeholder in s with a reference to its
// environment variable, quoted for where it sits. {{path}} and {{command}}
// come from the model's tool arguments, and read-only tools run without an
// approval prompt, so pasting the value in let a crafted path run code: bare
// (#168), and later inside a larger double-quoted string, where the single
// quotes added around it were literal (Aikido 806782001). The shell expands
// a variable once and never re-parses the result, whatever the quoting.
func expandTemplateVars(s string) string {
	var b strings.Builder
	var quote byte // 0, '\'' or '"': the quoting in effect at i
	// nest saves the quoting outside each open $( or ( and `, which start
	// fresh quoting; closer is what ends each.
	var nest []struct{ quote, closer byte }
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], "{{") {
			if end := strings.Index(s[i:], "}}"); end > 0 {
				if env, ok := templateEnv[s[i+2:i+end]]; ok {
					ref := "${" + env + "}"
					switch quote {
					case '"':
						b.WriteString(ref)
					case '\'':
						b.WriteString(`'"` + ref + `"'`)
					default:
						b.WriteString(`"` + ref + `"`)
					}
					i += end + 1
					continue
				}
			}
		}
		c := s[i]
		// A comment runs to the end of the line; a quote in it ("# don't")
		// opens nothing.
		if c == '#' && quote == 0 && (i == 0 || strings.IndexByte(" \t\n;&|(", s[i-1]) >= 0) {
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				end = len(s) - i
			}
			b.WriteString(s[i : i+end])
			i += end - 1
			continue
		}
		b.WriteByte(c)
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			i++
			b.WriteByte('(')
			nest = append(nest, struct{ quote, closer byte }{quote, ')'})
			quote = 0
		case c == '`' && len(nest) > 0 && nest[len(nest)-1].closer == '`' && quote == 0:
			quote = nest[len(nest)-1].quote
			nest = nest[:len(nest)-1]
		case c == '`':
			nest = append(nest, struct{ quote, closer byte }{quote, '`'})
			quote = 0
		case quote == '"':
			if c == '"' {
				quote = 0
			}
		case c == '(':
			nest = append(nest, struct{ quote, closer byte }{0, ')'})
		case c == ')' && len(nest) > 0 && nest[len(nest)-1].closer == ')':
			quote = nest[len(nest)-1].quote
			nest = nest[:len(nest)-1]
		case c == '\'' || c == '"':
			quote = c
		}
	}
	return b.String()
}

// stringArg returns input[key] when it is a string, or "".
func stringArg(input map[string]any, key string) string {
	v, _ := input[key].(string)
	return v
}
