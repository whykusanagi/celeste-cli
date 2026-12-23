//go:build cgo

// Multi-language tree-sitter parser. Supports Python, Rust, TypeScript,
// JavaScript, Go, Java, C, C++, C#, Ruby, PHP, Scala, and more via the
// language spec mappings in parser_ts_languages.go.
//
// Each language requires a tree-sitter grammar Go binding. Languages
// without an available Go binding fall back to the regex GenericParser.
package codegraph

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_c "github.com/tree-sitter/tree-sitter-c/bindings/go"
	tree_sitter_cpp "github.com/tree-sitter/tree-sitter-cpp/bindings/go"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"
	tree_sitter_php "github.com/tree-sitter/tree-sitter-php/bindings/go"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tree_sitter_ruby "github.com/tree-sitter/tree-sitter-ruby/bindings/go"
	tree_sitter_rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	tree_sitter_typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// MultiLangParser parses source files across multiple languages using
// tree-sitter grammars and the langSpec node type mappings.
type MultiLangParser struct {
	parser *tree_sitter.Parser
	langs  map[string]*tree_sitter.Language
}

// NewMultiLangParser initializes the parser with all available grammars.
func NewMultiLangParser() *MultiLangParser {
	m := &MultiLangParser{
		parser: tree_sitter.NewParser(),
		langs:  make(map[string]*tree_sitter.Language),
	}

	// Register all available grammars
	m.langs["python"] = tree_sitter.NewLanguage(tree_sitter_python.Language())
	m.langs["rust"] = tree_sitter.NewLanguage(tree_sitter_rust.Language())
	m.langs["typescript"] = tree_sitter.NewLanguage(tree_sitter_typescript.LanguageTypescript())
	m.langs["tsx"] = tree_sitter.NewLanguage(tree_sitter_typescript.LanguageTSX())
	m.langs["javascript"] = tree_sitter.NewLanguage(tree_sitter_typescript.LanguageTypescript()) // JS subset of TS grammar
	m.langs["java"] = tree_sitter.NewLanguage(tree_sitter_java.Language())
	m.langs["c"] = tree_sitter.NewLanguage(tree_sitter_c.Language())
	m.langs["cpp"] = tree_sitter.NewLanguage(tree_sitter_cpp.Language())
	m.langs["ruby"] = tree_sitter.NewLanguage(tree_sitter_ruby.Language())
	m.langs["php"] = tree_sitter.NewLanguage(tree_sitter_php.LanguagePHP())

	return m
}

// Close releases native resources.
func (m *MultiLangParser) Close() {
	if m.parser != nil {
		m.parser.Close()
		m.parser = nil
	}
}

// ParseFile reads a source file and returns extracted symbols and edges
// using the tree-sitter AST and language-specific node type mappings.
func (m *MultiLangParser) ParseFile(path string) (*ParseResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return m.ParseSource(path, data)
}

// ParseSource is ParseFile of content already read; path only names it.
func (m *MultiLangParser) ParseSource(path string, data []byte) (*ParseResult, error) {
	ext := strings.ToLower(filepath.Ext(path))
	lang := SupportedLanguage(ext)
	if lang == "" {
		return nil, fmt.Errorf("unsupported language for %s", path)
	}

	grammar, ok := m.langs[lang]
	if !ok {
		return nil, fmt.Errorf("no tree-sitter grammar for %s", lang)
	}

	spec, ok := langSpecs[lang]
	if !ok {
		return nil, fmt.Errorf("no lang spec for %s", lang)
	}

	// A .h header holding C++ gets the C++ grammar, which has classes,
	// namespaces and templates; the C grammar would miss them (#381).
	if lang == "c" && IsCppHeader(path, data) {
		lang, grammar, spec = "cpp", m.langs["cpp"], langSpecs["cpp"]
	}

	if err := m.parser.SetLanguage(grammar); err != nil {
		return nil, fmt.Errorf("set language %s: %w", lang, err)
	}

	tree := m.parser.Parse(data, nil)
	if tree == nil {
		return nil, fmt.Errorf("parse %s: tree-sitter returned nil", path)
	}
	defer tree.Close()

	result := &ParseResult{Source: data}
	w := &multiWalker{
		src:          data,
		path:         path,
		lang:         lang,
		spec:         &spec,
		result:       result,
		classSet:     nodeTypeSet(spec.ClassTypes),
		funcSet:      nodeTypeSet(spec.FunctionTypes),
		importSet:    nodeTypeSet(spec.ImportTypes),
		callSet:      nodeTypeSet(spec.CallTypes),
		decoratorSet: nodeTypeSet(spec.DecoratorTypes),
	}
	w.walk(tree.RootNode(), "")

	result.Symbols = deduplicateSymbols(result.Symbols)
	return result, nil
}

// multiWalker traverses a tree-sitter AST using language-specific
// node type mappings to extract symbols and edges.
type multiWalker struct {
	src               []byte
	path              string
	lang              string
	spec              *langSpec
	result            *ParseResult
	classSet          map[string]bool
	funcSet           map[string]bool
	importSet         map[string]bool
	callSet           map[string]bool
	decoratorSet      map[string]bool
	currentClassBases string // base-class names for the innermost class being walked
	// currentScope is the class chain the walk is directly inside
	// ("Geo.Qux"), Symbol.Scope of what it declares there. A function body
	// resets it: a function nested in a method has no class.
	currentScope string
	// fnScope is the Symbol.Scope of the function the walk is inside
	// (currentFn), the scope its outgoing edges start from.
	fnScope    string
	fnAccessor string
}

// rustImplType is the type a Rust impl block is for, without its path or
// type arguments: "Foo" for `impl<T> Tr for Foo<T>`, "Pt" for
// `impl X for geo::Pt`.
//
//	impl_item  trait: … (optional)  type: type_identifier | generic_type | scoped_type_identifier | …
//	generic_type  type: type_identifier | scoped_type_identifier
//	scoped_type_identifier  path: …  name: type_identifier
func (w *multiWalker) rustImplType(node *tree_sitter.Node) string {
	t := node.ChildByFieldName("type")
	for t != nil {
		switch t.Kind() {
		case "generic_type":
			t = t.ChildByFieldName("type")
		case "scoped_type_identifier":
			t = t.ChildByFieldName("name")
		default:
			return w.nodeText(t)
		}
	}
	return ""
}

func (w *multiWalker) nodeText(n *tree_sitter.Node) string {
	if n == nil {
		return ""
	}
	start := n.StartByte()
	end := n.EndByte()
	if end > uint(len(w.src)) {
		end = uint(len(w.src))
	}
	if start >= end {
		return ""
	}
	return string(w.src[start:end])
}

func (w *multiWalker) walk(node *tree_sitter.Node, currentFn string) {
	if node == nil {
		return
	}
	kind := node.Kind()

	// Class/struct/enum/trait declarations
	if w.classSet[kind] {
		name := w.extractName(node)
		if kind == "impl_item" {
			// `impl Trait for Type` names the trait first; its methods
			// belong to the type.
			name = w.rustImplType(node)
		}
		bases := w.classBaseNames(node)
		if name != "" {
			symKind := w.classifyClassKind(kind)
			w.result.Symbols = append(w.result.Symbols, Symbol{
				Name:        name,
				Kind:        symKind,
				File:        w.path,
				Line:        int(node.StartPosition().Row) + 1,
				BaseClasses: bases,
				Scope:       w.currentScope,
			})
		}
		// Save and restore currentClassBases and currentScope so nested
		// classes don't leak.
		prevBases, prevScope := w.currentClassBases, w.currentScope
		w.currentClassBases = bases
		if name != "" {
			w.currentScope = joinScope(w.currentScope, name)
		}
		// Recurse into class body for methods
		for i := uint(0); i < node.NamedChildCount(); i++ {
			w.walk(node.NamedChild(i), currentFn)
		}
		w.currentClassBases, w.currentScope = prevBases, prevScope
		return
	}

	// Function/method declarations
	if w.funcSet[kind] {
		name := w.extractName(node)
		accessor := ""
		if name != "" {
			symKind := SymbolFunction
			// Heuristic: if we're inside a class context or the node
			// type contains "method", treat as method
			if strings.Contains(kind, "method") || currentFn != "" && w.isMethodContext(node) {
				symKind = SymbolMethod
			}
			sig := w.buildSignature(node, name)

			// Collect decorator names and emit call edges. If this function is
			// wrapped in a decorated_definition node, each decorator child
			// produces an edge: functionName → decoratorTarget.
			// Confirmed AST shape (tree-sitter Python):
			//   decorated_definition
			//     decorator  (@otel_traced → identifier child)
			//     decorator  (@a.b       → attribute child)
			//     decorator  (@foo(arg)  → call child)
			//     function_definition
			var decNames []string
			if len(w.decoratorSet) > 0 {
				if parent := node.Parent(); parent != nil && parent.Kind() == "decorated_definition" {
					for i := uint(0); i < parent.NamedChildCount(); i++ {
						dec := parent.NamedChild(i)
						if dec != nil && w.decoratorSet[dec.Kind()] {
							if target := w.decoratorTarget(dec); target != "" {
								decNames = append(decNames, target)
							}
						}
					}
				}
			}

			decorators := strings.Join(decNames, ",")
			if w.lang == "python" && w.currentScope != "" {
				accessor = pythonAccessor(name, decorators)
			}
			for _, target := range decNames {
				w.result.Edges = append(w.result.Edges, RawEdge{
					SourceName:     name,
					SourceScope:    w.currentScope,
					sourceAccessor: accessor,
					TargetName:     target,
					Kind:           EdgeCalls,
				})
			}
			w.result.Symbols = append(w.result.Symbols, Symbol{
				Name:        name,
				Kind:        symKind,
				File:        w.path,
				Line:        int(node.StartPosition().Row) + 1,
				Signature:   sig,
				Decorators:  decorators,
				BaseClasses: w.currentClassBases,
				Scope:       w.currentScope,
			})
		}
		fnName := name
		if fnName == "" {
			fnName = currentFn
		}
		prevScope, prevFnScope, prevAccessor := w.currentScope, w.fnScope, w.fnAccessor
		if name != "" {
			w.fnScope, w.fnAccessor = w.currentScope, accessor
		}
		w.currentScope = ""
		for i := uint(0); i < node.NamedChildCount(); i++ {
			w.walk(node.NamedChild(i), fnName)
		}
		w.currentScope, w.fnScope, w.fnAccessor = prevScope, prevFnScope, prevAccessor
		return
	}

	// Import statements. Ruby has no import syntax: require is a plain
	// call, so only require/require_relative/load calls are imports and
	// every other call node falls through to the call-edge branch below.
	if w.importSet[kind] && (w.lang != "ruby" || rubyRequireName(w, node) != "") {
		name := w.extractImportName(node)
		if name != "" {
			w.result.Symbols = append(w.result.Symbols, Symbol{
				Name: name,
				Kind: SymbolImport,
				File: w.path,
				Line: int(node.StartPosition().Row) + 1,
			})
		}
		return
	}

	// Call expressions → edges
	if w.callSet[kind] && currentFn != "" {
		target := w.extractCallTarget(node)
		if target != "" {
			w.result.Edges = append(w.result.Edges, RawEdge{
				SourceName:     currentFn,
				SourceScope:    w.fnScope,
				sourceAccessor: w.fnAccessor,
				TargetName:     target,
				Constructor:    w.receiverConstructor(node),
				Kind:           EdgeCalls,
				SelfCall:       w.fnScope != "" && w.isSelfCall(node),
			})
		}
		for i := uint(0); i < node.NamedChildCount(); i++ {
			w.walk(node.NamedChild(i), currentFn)
		}
		return
	}

	// Variable declarations that bind arrow functions (JS/TS pattern)
	if (kind == "lexical_declaration" || kind == "variable_declaration") &&
		(w.lang == "javascript" || w.lang == "typescript" || w.lang == "tsx") {
		for i := uint(0); i < node.NamedChildCount(); i++ {
			child := node.NamedChild(i)
			if child != nil && child.Kind() == "variable_declarator" {
				w.handleVarDeclarator(child, currentFn)
			}
		}
		return
	}

	// A property read calls its getter, an assignment the setter (#45).
	// Recurse as usual so nested attributes and calls on the RHS survive.
	if w.lang == "python" && kind == "attribute" && currentFn != "" {
		w.pythonAttribute(node, currentFn)
	}

	// Default: recurse
	for i := uint(0); i < node.NamedChildCount(); i++ {
		w.walk(node.NamedChild(i), currentFn)
	}
}

func (w *multiWalker) pythonAttribute(node *tree_sitter.Node, fn string) {
	name := w.nodeText(node.ChildByFieldName("attribute"))
	if name == "" {
		return
	}
	obj := node.ChildByFieldName("object")
	e := RawEdge{
		SourceName: fn, SourceScope: w.fnScope, sourceAccessor: w.fnAccessor,
		TargetName: name, Kind: EdgeCalls, targetAccessor: "getter",
		SelfCall:    obj != nil && obj.Kind() == "identifier" && w.nodeText(obj) == "self",
		Constructor: w.pythonConstructor(obj),
	}
	// A tuple or list may itself be a binding target. Stop at any other
	// expression: obj.child in obj.child.name = value is still a read.
	target := node
	for parent := target.Parent(); parent != nil; parent = target.Parent() {
		switch parent.Kind() {
		case "parenthesized_expression", "tuple_pattern", "list_pattern", "pattern_list", "expression_list":
			target = parent
			continue
		case "assignment", "augmented_assignment", "for_statement", "for_in_clause":
			if left := parent.ChildByFieldName("left"); left != nil && left.Equals(*target) {
				if parent.Kind() == "augmented_assignment" {
					w.result.Edges = append(w.result.Edges, e) // x += y reads then writes
				}
				e.targetAccessor = "setter"
			}
		case "delete_statement":
			e.targetAccessor = "deleter"
		case "call":
			if callee := parent.ChildByFieldName("function"); callee != nil && callee.Equals(*target) {
				return // ordinary method call, recorded by the call walker
			}
		}
		break
	}
	w.result.Edges = append(w.result.Edges, e)
}

// extractName gets the identifier name from a declaration node.
func (w *multiWalker) extractName(node *tree_sitter.Node) string {
	// Try the configured name field first
	if w.spec.NameField != "" {
		if child := node.ChildByFieldName(w.spec.NameField); child != nil {
			text := w.nodeText(child)
			// For C/C++ declarators, strip pointer/ref markers and parens
			if w.spec.NameField == "declarator" {
				if q := cppDeclaredName(child); q != nil {
					// Already a bare qualified name; extractCIdentifier
					// would cut it at a template's "(" or "*".
					return cppQualifiedName(w, q)
				}
				text = extractCIdentifier(text)
			}
			return text
		}
	}
	// Fallback: try "name" field
	if child := node.ChildByFieldName("name"); child != nil {
		return w.nodeText(child)
	}
	// Last resort: first identifier child
	for i := uint(0); i < node.NamedChildCount(); i++ {
		child := node.NamedChild(i)
		if child.Kind() == "identifier" || child.Kind() == "type_identifier" {
			return w.nodeText(child)
		}
	}
	return ""
}

// extractImportName gets the module/package name from an import node.
func (w *multiWalker) extractImportName(node *tree_sitter.Node) string {
	if w.lang == "ruby" {
		return rubyRequireName(w, node)
	}
	// Python: import_from_statement has "module_name" field
	if child := node.ChildByFieldName("module_name"); child != nil {
		return w.nodeText(child)
	}
	// JS/TS: source field contains the string literal
	if child := node.ChildByFieldName("source"); child != nil {
		return strings.Trim(w.nodeText(child), "'\"`")
	}
	// Go: import_declaration contains import_spec with path
	if child := node.ChildByFieldName("path"); child != nil {
		return strings.Trim(w.nodeText(child), "\"")
	}
	// Rust: use_declaration — get the whole path
	if w.lang == "rust" {
		for i := uint(0); i < node.NamedChildCount(); i++ {
			child := node.NamedChild(i)
			k := child.Kind()
			if k == "scoped_identifier" || k == "identifier" || k == "use_wildcard" || k == "scoped_use_list" {
				return w.nodeText(child)
			}
		}
	}
	// Java/C#/Scala: identifier or scoped_identifier
	for i := uint(0); i < node.NamedChildCount(); i++ {
		child := node.NamedChild(i)
		k := child.Kind()
		if k == "scoped_identifier" || k == "identifier" || k == "qualified_name" {
			return w.nodeText(child)
		}
		// C/C++ preproc_include: string_literal or system_lib_string
		if k == "string_literal" || k == "system_lib_string" {
			return strings.Trim(w.nodeText(child), "\"<>")
		}
	}
	// Fallback: first named child text
	if node.NamedChildCount() > 0 {
		return w.nodeText(node.NamedChild(0))
	}
	return ""
}

// receiverConstructor recognizes Circle(2).area() without guessing a
// receiver from argument text, chained calls or ordinary variable names.
func (w *multiWalker) receiverConstructor(node *tree_sitter.Node) string {
	if w.lang != "python" {
		return ""
	}
	fn := node.ChildByFieldName("function")
	if fn == nil || fn.Kind() != "attribute" {
		return ""
	}
	return w.pythonConstructor(fn.ChildByFieldName("object"))
}

func (w *multiWalker) pythonConstructor(obj *tree_sitter.Node) string {
	if obj == nil || obj.Kind() != "call" {
		return ""
	}
	if ctor := obj.ChildByFieldName("function"); ctor != nil && ctor.Kind() == "identifier" {
		return w.nodeText(ctor)
	}
	return ""
}

// extractCallTarget gets the function/method name from a call node.
func (w *multiWalker) extractCallTarget(node *tree_sitter.Node) string {
	if w.lang == "php" {
		return w.phpCallTarget(node)
	}
	// Try "function" field (JS/TS/Go/Rust/Java/C/C++)
	if fn := node.ChildByFieldName("function"); fn != nil {
		return w.identFromExpr(fn)
	}
	// Try "method" field (Java method_invocation)
	if method := node.ChildByFieldName("method"); method != nil {
		return w.nodeText(method)
	}
	// Try "name" field (Ruby, PHP)
	if name := node.ChildByFieldName("name"); name != nil {
		return w.nodeText(name)
	}
	// Python: call node has first child as the callee
	if w.lang == "python" && node.NamedChildCount() > 0 {
		return w.identFromExpr(node.NamedChild(0))
	}
	return ""
}

// isSelfCall reports whether a call node calls a method of the caller's
// own class: $this->m(), self::m() and static::m() in PHP; this.m() and a
// call with no receiver in Java; self.m and a receiverless call in Ruby;
// this->m() and an unqualified call in C++ (Aikido review of #414).
// Python and JS/TS spell the receiver out (self.m, this.m), which
// selfCallee reads from the target name instead.
func (w *multiWalker) isSelfCall(node *tree_sitter.Node) bool {
	switch w.lang {
	case "php":
		switch node.Kind() {
		case "member_call_expression", "nullsafe_member_call_expression":
			obj := node.ChildByFieldName("object")
			return obj != nil && w.nodeText(obj) == "$this"
		case "scoped_call_expression":
			scope := node.ChildByFieldName("scope")
			if scope == nil {
				return false
			}
			s := strings.ToLower(w.nodeText(scope))
			return s == "self" || s == "static"
		}
	case "java":
		if node.Kind() == "method_invocation" {
			obj := node.ChildByFieldName("object")
			return obj == nil || obj.Kind() == "this"
		}
	case "ruby":
		if node.Kind() == "call" {
			recv := node.ChildByFieldName("receiver")
			return recv == nil || recv.Kind() == "self"
		}
	case "cpp":
		fn := node.ChildByFieldName("function")
		if fn == nil {
			return false
		}
		switch fn.Kind() {
		case "identifier":
			return true
		case "field_expression":
			arg := fn.ChildByFieldName("argument")
			return arg != nil && arg.Kind() == "this"
		}
	}
	return false
}

// phpCallTarget returns the callee name of a PHP call node. PHP names are
// "name" / "qualified_name" nodes, which identFromExpr does not know, so
// plain calls such as refresh_session() used to produce no edge (#347).
//
//	function_call_expression        function: name | qualified_name | relative_name
//	member_call_expression          name: name  ($obj->m())
//	nullsafe_member_call_expression name: name  ($obj?->m())
//	scoped_call_expression          name: name  (Cls::m())
//
// A namespaced call (\App\f()) resolves to its last segment, the name the
// function declaration is indexed under. Dynamic callees ($fn(), $o->$m())
// have no static target and return "".
func (w *multiWalker) phpCallTarget(node *tree_sitter.Node) string {
	callee := node.ChildByFieldName("name")
	if node.Kind() == "function_call_expression" {
		callee = node.ChildByFieldName("function")
	}
	if callee == nil {
		return ""
	}
	switch callee.Kind() {
	case "name":
		return w.nodeText(callee)
	case "qualified_name", "relative_name":
		text := w.nodeText(callee)
		if i := strings.LastIndexByte(text, '\\'); i >= 0 {
			text = text[i+1:]
		}
		return strings.TrimSpace(text)
	}
	return ""
}

// rubyRequireName returns the required path of a Ruby
// `require "x"` / `require_relative "x"` / `load "x"` call, or "" when the
// call is anything else.
//
//	call  method: identifier ("require")  arguments: argument_list → string → string_content
func rubyRequireName(w *multiWalker, node *tree_sitter.Node) string {
	if node.Kind() != "call" || node.ChildByFieldName("receiver") != nil {
		return ""
	}
	switch w.nodeText(node.ChildByFieldName("method")) {
	case "require", "require_relative", "load":
	default:
		return ""
	}
	args := node.ChildByFieldName("arguments")
	if args == nil || args.NamedChildCount() == 0 {
		return ""
	}
	arg := args.NamedChild(0)
	if arg == nil || arg.Kind() != "string" {
		return ""
	}
	return strings.Trim(w.nodeText(arg), "'\"")
}

// decoratorTarget returns the callable name from a Python decorator node.
// Handles three forms confirmed by AST diagnostic:
//   - @foo       → decorator has identifier child → returns "foo"
//   - @a.b       → decorator has attribute child → returns "a.b"
//   - @foo(arg)  → decorator has call child → delegates to extractCallTarget
func (w *multiWalker) decoratorTarget(dec *tree_sitter.Node) string {
	for i := uint(0); i < dec.NamedChildCount(); i++ {
		child := dec.NamedChild(i)
		if child == nil {
			continue
		}
		if child.Kind() == "call" {
			return w.extractCallTarget(child)
		}
		if t := w.identFromExpr(child); t != "" {
			return t
		}
	}
	return ""
}

// classBaseNames extracts base-class names from a class definition node.
// For Python, the class_definition has a "superclasses" field of kind
// argument_list; each named child is an identifier or attribute node.
// Confirmed AST shape via diagnostic (2026-06-02):
//
//	class Plottable(Protocol):
//	  superclasses → argument_list → [identifier "Protocol"]
//
// Returns a comma-separated string of names, or "" if there are no bases.
func (w *multiWalker) classBaseNames(classNode *tree_sitter.Node) string {
	superclasses := classNode.ChildByFieldName("superclasses")
	if superclasses == nil {
		return ""
	}
	var names []string
	for i := uint(0); i < superclasses.NamedChildCount(); i++ {
		child := superclasses.NamedChild(i)
		if child == nil {
			continue
		}
		if name := w.identFromExpr(child); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ",")
}

// identFromExpr extracts an identifier from an expression node.
func (w *multiWalker) identFromExpr(node *tree_sitter.Node) string {
	if node == nil {
		return ""
	}
	switch node.Kind() {
	case "identifier", "type_identifier":
		return w.nodeText(node)
	case "member_expression", "field_expression", "attribute":
		// obj.method → "obj.method"
		obj := node.ChildByFieldName("object")
		prop := node.ChildByFieldName("property")
		if prop == nil {
			prop = node.ChildByFieldName("attribute")
		}
		if prop == nil {
			prop = node.ChildByFieldName("field")
		}
		if obj != nil && prop != nil {
			return w.nodeText(obj) + "." + w.nodeText(prop)
		}
		if prop != nil {
			return w.nodeText(prop)
		}
	case "scoped_identifier":
		// Rust geo::f, crate::a::b, Vec::<T>::new, <T as Tr>::m: the
		// name field is the last segment. The whole path ("geo::f") never
		// matched a symbol, since the resolver only strips "." qualifiers
		// (#397).
		//   scoped_identifier  path: identifier | scoped_identifier | generic_type | bracketed_type  name: identifier
		if name := node.ChildByFieldName("name"); name != nil {
			return w.nodeText(name)
		}
	case "generic_function":
		// Rust f::<T>(): generic_function  function: identifier | scoped_identifier | field_expression
		return w.identFromExpr(node.ChildByFieldName("function"))
	case "qualified_identifier":
		// C++ ns::f, Cls::f, ns::a::b, ::f, ns::f<T>: the qualified
		// callee with any leading "::" and template arguments dropped
		// ("geo::a::b", "std::vector::size"). The indexer resolves it
		// exactly (an out-of-line "Shape::make") or by its last segment
		// (a function defined inside a namespace block) (#397).
		return cppQualifiedName(w, node)
	case "template_function":
		// C++ f<T>(): template_function  name: identifier  arguments: template_argument_list
		return w.identFromExpr(node.ChildByFieldName("name"))
	}
	return ""
}

// classifyClassKind maps a tree-sitter node type to the appropriate SymbolKind.
func (w *multiWalker) classifyClassKind(nodeType string) SymbolKind {
	switch {
	case strings.Contains(nodeType, "interface") || strings.Contains(nodeType, "protocol") || strings.Contains(nodeType, "trait"):
		return SymbolInterface
	case strings.Contains(nodeType, "struct"):
		return SymbolStruct
	case strings.Contains(nodeType, "enum"):
		return SymbolType
	case strings.Contains(nodeType, "type_declaration") || strings.Contains(nodeType, "type_definition"):
		return SymbolType
	default:
		return SymbolClass
	}
}

// isMethodContext checks if a function node is inside a class body.
func (w *multiWalker) isMethodContext(node *tree_sitter.Node) bool {
	parent := node.Parent()
	for parent != nil {
		pk := parent.Kind()
		if w.classSet[pk] {
			return true
		}
		// Stop at module/program level
		if pk == "program" || pk == "source_file" || pk == "module" {
			return false
		}
		parent = parent.Parent()
	}
	return false
}

// buildSignature constructs a human-readable signature from a function node.
func (w *multiWalker) buildSignature(node *tree_sitter.Node, name string) string {
	var b strings.Builder
	b.WriteString(name)

	// Try "parameters" field
	if params := node.ChildByFieldName("parameters"); params != nil {
		b.WriteString(w.nodeText(params))
	} else {
		b.WriteString("()")
	}

	// Try return type
	if ret := node.ChildByFieldName("return_type"); ret != nil {
		b.WriteString(" ")
		b.WriteString(w.nodeText(ret))
	} else if ret := node.ChildByFieldName("type"); ret != nil {
		b.WriteString(" ")
		b.WriteString(w.nodeText(ret))
	}

	return b.String()
}

// handleVarDeclarator handles `const x = () => ...` patterns in JS/TS.
func (w *multiWalker) handleVarDeclarator(decl *tree_sitter.Node, currentFn string) {
	nameNode := decl.ChildByFieldName("name")
	value := decl.ChildByFieldName("value")
	if nameNode == nil || value == nil {
		return
	}
	name := w.nodeText(nameNode)
	vkind := value.Kind()
	if vkind == "arrow_function" || vkind == "function_expression" || vkind == "function" {
		w.result.Symbols = append(w.result.Symbols, Symbol{
			Name:      name,
			Kind:      SymbolFunction,
			File:      w.path,
			Line:      int(decl.StartPosition().Row) + 1,
			Signature: w.buildSignature(value, name),
		})
		prevFnScope := w.fnScope
		w.fnScope = "" // stored without a scope, above
		for i := uint(0); i < value.NamedChildCount(); i++ {
			w.walk(value.NamedChild(i), name)
		}
		w.fnScope = prevFnScope
		return
	}
	for i := uint(0); i < decl.NamedChildCount(); i++ {
		w.walk(decl.NamedChild(i), currentFn)
	}
}

// multiLangGrammars is the set of languages that have tree-sitter Go
// bindings available. Checked by tryMultiParser without allocating a parser.
var multiLangGrammars = map[string]bool{
	"python": true, "rust": true, "typescript": true, "tsx": true,
	"javascript": true, "java": true, "c": true, "cpp": true,
	"ruby": true, "php": true,
}

// tryMultiParser returns true if the multi-language parser supports this file.
func (idx *Indexer) tryMultiParser(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	lang := SupportedLanguage(ext)
	if lang == "" || lang == "go" {
		return false // Go has its own AST parser
	}
	return multiLangGrammars[lang] && langSpecs[lang].FunctionTypes != nil
}

// cppDeclaredName returns the qualified_identifier declarator of a C++
// out-of-line definition (int Shape::make(), Shape::~Shape(),
// int* geo::a::ptr()), or nil when the declarator is not qualified (every
// C declarator). The definition is indexed under the whole qualified name
// (see cppQualifiedName), not its last segment: members of different
// classes defined in one .cpp (Circle::draw, Square::draw) must stay
// distinct symbols (#397).
//
//	function_definition
//	  declarator: pointer_declarator | reference_declarator   (optional, nested)
//	    function_declarator
//	      declarator: qualified_identifier
func cppDeclaredName(decl *tree_sitter.Node) *tree_sitter.Node {
	for n := decl; n != nil; {
		switch n.Kind() {
		case "qualified_identifier":
			return n
		case "function_declarator", "pointer_declarator":
			n = n.ChildByFieldName("declarator")
		case "reference_declarator":
			// The referenced declarator is reference_declarator's
			// only named child; the grammar gives it no field name.
			if n.NamedChildCount() == 0 {
				return nil
			}
			n = n.NamedChild(n.NamedChildCount() - 1)
		default:
			return nil
		}
	}
	return nil
}

// cppQualifiedName renders a C++ name as scope::...::name with a leading
// "::" and all template arguments dropped, so a definition and the calls
// to it spell it the same way: template <class T> void Box<T>::put() and
// Box<int>::put() are both "Box::put", ::f() is "f", ns::f<T>() is
// "ns::f". It returns "" for a name it cannot render.
//
//	qualified_identifier  scope: namespace_identifier | type_identifier | template_type | …  (absent for ::f)
//	                      name: identifier | qualified_identifier | template_function | destructor_name | operator_name | …
func cppQualifiedName(w *multiWalker, node *tree_sitter.Node) string {
	if node == nil {
		return ""
	}
	switch node.Kind() {
	case "qualified_identifier":
		name := cppQualifiedName(w, node.ChildByFieldName("name"))
		if name == "" {
			return ""
		}
		scope := cppQualifiedName(w, node.ChildByFieldName("scope"))
		if scope == "" {
			return name
		}
		return scope + "::" + name
	case "template_function", "template_type", "template_method":
		return cppQualifiedName(w, node.ChildByFieldName("name"))
	}
	return w.nodeText(node)
}

// extractCIdentifier strips pointer/ref markers and parens from a C/C++
// declarator to get the bare function name.
func extractCIdentifier(s string) string {
	s = strings.TrimLeft(s, "*&")
	if idx := strings.IndexByte(s, '('); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}
