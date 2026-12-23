package codegraph

import (
	"regexp"
	"strings"
	"unicode"
)

// ShinglesForSymbol generates enriched shingles for a symbol, used as input
// to MinHash for semantic similarity search. Each shingle is a lowercased token
// derived from the symbol's name, types, body references, package, and comments.
//
// The final token list is filtered through the embedded stopwords.json
// (celeste-stopwords v1.0.0, CC BY 4.0) via stopWords.Filter. The filter
// applies the universal set plus the per-language set identified by lang.
// Pass "" for lang to apply only the universal set — this is the right
// choice for callers that don't know the file's language.
func ShinglesForSymbol(sym Symbol, source []byte, lang string) []string {
	return shinglesFromLines(sym, strings.Split(string(source), "\n"), lang)
}

// Indexing computes line boundaries once per file, not twice per symbol.
func shinglesFromLines(sym Symbol, source []string, lang string) []string {
	var shingles []string

	// 1. Name parts (split camelCase/snake_case)
	shingles = append(shingles, splitIdentifier(sym.Name)...)

	// 2. Parameter/return types from signature
	if sym.Signature != "" {
		shingles = append(shingles, extractTypeTokens(sym.Signature)...)
	}

	// 3. Referenced identifiers in body (top 20 by frequency)
	if len(source) > 0 {
		shingles = append(shingles, extractBodyIdentifiers(source, sym)...)
	}

	// 4. Package name
	if sym.Package != "" {
		shingles = append(shingles, splitIdentifier(sym.Package)...)
	}

	// 5. Comment keywords (if present in source)
	if len(source) > 0 {
		shingles = append(shingles, extractCommentTokens(source, sym)...)
	}

	deduped := deduplicateLowercase(shingles)

	// Apply the embedded stop-word filter. Removes universal-noise
	// tokens ("get", "set", "error", "string") and per-language noise
	// ("ctx", "err" for Go; "self", "none" for Python; etc.) from the
	// final shingle set. The filtered set becomes the MinHash input,
	// meaning stopped tokens never consume MinHash signature slots and
	// search precision improves materially for queries that share any
	// of these common tokens.
	//
	// The filter is a no-op (returns input) when stopWords is nil.
	if stopWords != nil {
		deduped = stopWords.Filter(deduped, lang)
	}
	return deduped
}

// splitIdentifier splits a camelCase, PascalCase, or snake_case identifier
// into its constituent words, all lowercased. Compound identifiers
// registered in stopwords.json (e.g. "jquery", "github", "mysql") are
// preserved as a single atomic token — this prevents proper-noun
// framework names from decomposing into common English words that
// pollute search, complementing the splitCamelCase 3+ uppercase fix
// with a belt-and-suspenders check for full-name matches.
func splitIdentifier(name string) []string {
	// Compound check: if the full lowercased name is a known compound
	// identifier, emit it atomically and skip splitting entirely. This
	// handles the case where the identifier IS the compound name (e.g.,
	// a variable named `jquery` or `mysql`). splitCamelCase already
	// handles JQueryStatic → [JQuery, Static] for PascalCase cases.
	if stopWords != nil && stopWords.IsCompound(name) {
		return []string{strings.ToLower(name)}
	}

	// First handle snake_case
	if strings.Contains(name, "_") {
		parts := strings.Split(name, "_")
		var result []string
		for _, p := range parts {
			if p == "" {
				continue
			}
			// Recursively split camelCase parts
			result = append(result, splitCamelCase(p)...)
		}
		return lowercase(result)
	}
	return lowercase(splitCamelCase(name))
}

// splitCamelCase splits a camelCase or PascalCase string into words.
//
// "HTTPServer"     -> ["HTTP", "Server"]
// "parseJSON"      -> ["parse", "JSON"]
// "HTMLToMarkdown" -> ["HTML", "To", "Markdown"]
// "JQueryStatic"   -> ["JQuery", "Static"]     // fixed — see below
// "IFoo"           -> ["IFoo"]                 // fixed
// "IPv4"           -> ["IPv4"]                 // fixed
// "OAuth2"         -> ["OAuth2"]               // fixed
//
// The "end of acronym" rule requires THREE consecutive uppercase letters
// before a lowercase boundary — not two. Previously, any Upper-Upper-lower
// triple fired the rule, which split PascalCase identifiers like JQuery
// and IFoo into single-letter first tokens ["J", "Query"] / ["I", "Foo"].
// That decomposition caused the jQueryStatic pollution problem documented
// in celeste-stopwords Issue #1: searches for "query" would match
// JQueryStatic via the stray "query" token, and ~1,650 other identifiers
// exhibited the same bug across a 31-repo training corpus.
//
// Requiring 3+ uppercase letters treats HTTP/HTML/CSV/XML as acronyms
// (correct split) while treating JQ/IF/IP/OA/VN/XD as PascalCase word
// starts (no acronym split). See celeste-stopwords commit 5f0ea41 for
// the simulation evidence.
func splitCamelCase(s string) []string {
	if s == "" {
		return nil
	}

	runes := []rune(s)
	var words []string
	start := 0

	for i := 1; i < len(runes); i++ {
		// Transition: lower -> Upper marks a new word
		if unicode.IsLower(runes[i-1]) && unicode.IsUpper(runes[i]) {
			words = append(words, string(runes[start:i]))
			start = i
			continue
		}

		// Transition: Upper -> Upper -> Upper -> lower marks end of acronym.
		// Requires 3+ consecutive uppers; two caps followed by lower is a
		// PascalCase word boundary (JQuery, IFoo), not an acronym edge.
		// "HTTPServer" at i=5 ('e'): runes[2..4] = T,T,P all upper → emit "HTTP".
		// "JQueryStatic" at i=2 ('u'): only J,Q upper, fails the i>2 gate → skip.
		if i > 2 && unicode.IsUpper(runes[i-1]) && unicode.IsUpper(runes[i-2]) && unicode.IsUpper(runes[i-3]) && unicode.IsLower(runes[i]) {
			words = append(words, string(runes[start:i-1]))
			start = i - 1
			continue
		}
	}

	// Add the last word
	if start < len(runes) {
		words = append(words, string(runes[start:]))
	}

	return words
}

// extractTypeTokens extracts identifier parts from a function signature.
func extractTypeTokens(signature string) []string {
	// Remove common syntax characters
	cleaned := strings.NewReplacer(
		"(", " ", ")", " ", ",", " ", "*", " ", "&", " ",
		"[", " ", "]", " ", "{", " ", "}", " ",
		"func ", " ", "...", " ",
	).Replace(signature)

	var tokens []string
	for _, word := range strings.Fields(cleaned) {
		// Split dotted names: http.ResponseWriter -> [http, ResponseWriter]
		parts := strings.Split(word, ".")
		for _, part := range parts {
			if part == "" {
				continue
			}
			tokens = append(tokens, splitIdentifier(part)...)
		}
	}
	return tokens
}

// identifierRegex matches Go-style identifiers.
var identifierRegex = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// extractBodyIdentifiers finds the most frequently referenced identifiers in
// a function body. Returns split parts of the top 20 identifiers.
func extractBodyIdentifiers(source []string, sym Symbol) []string {
	// Find the approximate body of the symbol in source
	body := findSymbolBody(source, sym)
	if body == "" {
		return nil
	}

	// Count identifier frequencies
	freqs := make(map[string]int)
	matches := identifierRegex.FindAllString(body, -1)
	for _, m := range matches {
		if isKeyword(m) || len(m) <= 1 {
			continue
		}
		freqs[m]++
	}

	// Get top 20 by frequency
	type entry struct {
		name  string
		count int
	}
	var entries []entry
	for name, count := range freqs {
		entries = append(entries, entry{name, count})
	}
	// Simple selection sort for top 20 (small N)
	for i := 0; i < len(entries) && i < 20; i++ {
		maxIdx := i
		for j := i + 1; j < len(entries); j++ {
			if entries[j].count > entries[maxIdx].count || (entries[j].count == entries[maxIdx].count && entries[j].name < entries[maxIdx].name) {
				maxIdx = j
			}
		}
		entries[i], entries[maxIdx] = entries[maxIdx], entries[i]
	}

	limit := 20
	if len(entries) < limit {
		limit = len(entries)
	}

	var result []string
	for _, e := range entries[:limit] {
		result = append(result, splitIdentifier(e.name)...)
	}
	return result
}

// findSymbolBody extracts the approximate body text for a symbol from source.
func findSymbolBody(lines []string, sym Symbol) string {

	if sym.Line <= 0 || sym.Line > len(lines) {
		return ""
	}

	// This approximation includes up to 50 lines from the declaration.
	start := sym.Line - 1
	end := start + 50
	if end > len(lines) {
		end = len(lines)
	}

	return strings.Join(lines[start:end], "\n")
}

// extractCommentTokens finds comment text near a symbol and extracts keywords.
func extractCommentTokens(lines []string, sym Symbol) []string {

	if sym.Line <= 0 || sym.Line > len(lines) {
		return nil
	}

	// Look at lines immediately before the symbol for doc comments
	var commentLines []string
	for i := sym.Line - 2; i >= 0 && i >= sym.Line-5; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "//") {
			comment := strings.TrimPrefix(trimmed, "//")
			comment = strings.TrimSpace(comment)
			commentLines = append(commentLines, comment)
		} else if strings.HasPrefix(trimmed, "#") {
			comment := strings.TrimPrefix(trimmed, "#")
			comment = strings.TrimSpace(comment)
			commentLines = append(commentLines, comment)
		} else {
			break
		}
	}

	var tokens []string
	for _, line := range commentLines {
		words := strings.Fields(line)
		for _, w := range words {
			// Remove punctuation
			cleaned := strings.Trim(w, ".,;:!?()[]{}\"'`")
			if len(cleaned) > 2 && !isKeyword(cleaned) {
				tokens = append(tokens, cleaned)
			}
		}
	}
	return tokens
}

// keywords contains common language keywords that should not be used as shingles.
var keywords = map[string]bool{
	"func": true, "return": true, "if": true, "else": true, "for": true,
	"range": true, "var": true, "const": true, "type": true, "struct": true,
	"interface": true, "package": true, "import": true, "switch": true,
	"case": true, "default": true, "break": true, "continue": true,
	"defer": true, "go": true, "select": true, "chan": true, "map": true,
	"make": true, "new": true, "nil": true, "true": true, "false": true,
	"def": true, "class": true, "self": true, "from": true, "with": true,
	"as": true, "in": true, "not": true, "and": true, "or": true,
	"function": true, "let": true, "this": true, "async": true, "await": true,
	"pub": true, "use": true, "mod": true, "impl": true, "trait": true,
	"the": true, "is": true, "are": true, "was": true, "been": true,
}

func isKeyword(s string) bool {
	return keywords[strings.ToLower(s)]
}

func lowercase(ss []string) []string {
	result := make([]string, len(ss))
	for i, s := range ss {
		result[i] = strings.ToLower(s)
	}
	return result
}

func deduplicateLowercase(ss []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, s := range ss {
		lower := strings.ToLower(s)
		if !seen[lower] && lower != "" {
			seen[lower] = true
			result = append(result, lower)
		}
	}
	return result
}
