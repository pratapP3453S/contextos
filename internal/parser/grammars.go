package parser

import (
	"unsafe"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	tsc "github.com/tree-sitter/tree-sitter-c/bindings/go"
	tscs "github.com/tree-sitter/tree-sitter-c-sharp/bindings/go"
	tscpp "github.com/tree-sitter/tree-sitter-cpp/bindings/go"
	tsgo "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tsjava "github.com/tree-sitter/tree-sitter-java/bindings/go"
	tsjs "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tskt "github.com/alexaandru/go-sitter-forest/kotlin"
	tsphp "github.com/tree-sitter/tree-sitter-php/bindings/go"
	tspy "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tsrb "github.com/tree-sitter/tree-sitter-ruby/bindings/go"
	tsrs "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	tsts "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// LangRule describes how to extract symbols/imports/calls for one language.
type LangRule struct {
	LangFn       func() *tree_sitter.Language
	SymbolKinds  map[string]string // node kind -> symbol kind
	ImportNodes  map[string]bool
	CallNodes    map[string]bool
	RubyRequires bool // treat `call` nodes starting with require as imports
}

func wrap(fn func() unsafe.Pointer) func() *tree_sitter.Language {
	return func() *tree_sitter.Language { return tree_sitter.NewLanguage(fn()) }
}

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func kinds(pairs ...string) map[string]string {
	m := make(map[string]string, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return m
}

var grammarRegistry = map[string]LangRule{
	"go": {
		LangFn: wrap(tsgo.Language),
		SymbolKinds: kinds(
			"function_declaration", "function",
			"method_declaration", "method",
			"type_declaration", "type",
		),
		ImportNodes: set("import_spec"),
		CallNodes:   set("call_expression"),
	},
	"ts": {
		LangFn: wrap(tsts.LanguageTypescript),
		SymbolKinds: kinds(
			"function_declaration", "function",
			"class_declaration", "class",
			"interface_declaration", "interface",
			"method_definition", "method",
			"type_alias_declaration", "type",
			"enum_declaration", "enum",
		),
		ImportNodes: set("import_statement"),
		CallNodes:   set("call_expression"),
	},
	"tsx": {
		LangFn: wrap(tsts.LanguageTSX),
		SymbolKinds: kinds(
			"function_declaration", "function",
			"class_declaration", "class",
			"interface_declaration", "interface",
			"method_definition", "method",
			"type_alias_declaration", "type",
			"enum_declaration", "enum",
		),
		ImportNodes: set("import_statement"),
		CallNodes:   set("call_expression"),
	},
	"js": {
		LangFn: wrap(tsjs.Language),
		SymbolKinds: kinds(
			"function_declaration", "function",
			"class_declaration", "class",
			"method_definition", "method",
		),
		ImportNodes: set("import_statement"),
		CallNodes:   set("call_expression"),
	},
	"jsx": {
		LangFn: wrap(tsjs.Language),
		SymbolKinds: kinds(
			"function_declaration", "function",
			"class_declaration", "class",
			"method_definition", "method",
		),
		ImportNodes: set("import_statement"),
		CallNodes:   set("call_expression"),
	},
	"py": {
		LangFn: wrap(tspy.Language),
		SymbolKinds: kinds(
			"function_definition", "function",
			"class_definition", "class",
		),
		ImportNodes: set("import_statement", "import_from_statement"),
		CallNodes:   set("call"),
	},
	"java": {
		LangFn: wrap(tsjava.Language),
		SymbolKinds: kinds(
			"class_declaration", "class",
			"interface_declaration", "interface",
			"record_declaration", "record",
			"enum_declaration", "enum",
			"method_declaration", "method",
		),
		ImportNodes: set("import_declaration"),
		CallNodes:   set("method_invocation"),
	},
	"cs": {
		LangFn: wrap(tscs.Language),
		SymbolKinds: kinds(
			"class_declaration", "class",
			"interface_declaration", "interface",
			"struct_declaration", "struct",
			"record_declaration", "record",
			"method_declaration", "method",
		),
		ImportNodes: set("using_directive"),
		CallNodes:   set("invocation_expression"),
	},
	"rs": {
		LangFn: wrap(tsrs.Language),
		SymbolKinds: kinds(
			"function_item", "function",
			"struct_item", "struct",
			"enum_item", "enum",
			"trait_item", "trait",
			"impl_item", "impl",
		),
		ImportNodes: set("use_declaration"),
		CallNodes:   set("call_expression"),
	},
	"c": {
		LangFn: wrap(tsc.Language),
		SymbolKinds: kinds(
			"function_definition", "function",
			"struct_specifier", "struct",
			"enum_specifier", "enum",
			"type_definition", "type",
		),
		ImportNodes: set("preproc_include"),
		CallNodes:   set("call_expression"),
	},
	"cpp": {
		LangFn: wrap(tscpp.Language),
		SymbolKinds: kinds(
			"function_definition", "function",
			"struct_specifier", "struct",
			"enum_specifier", "enum",
			"type_definition", "type",
			"class_specifier", "class",
			"namespace_definition", "namespace",
		),
		ImportNodes: set("preproc_include"),
		CallNodes:   set("call_expression"),
	},
	"php": {
		LangFn: wrap(tsphp.LanguagePHP),
		SymbolKinds: kinds(
			"class_declaration", "class",
			"interface_declaration", "interface",
			"trait_declaration", "trait",
			"function_definition", "function",
			"method_declaration", "method",
		),
		ImportNodes: set("namespace_use_declaration"),
		CallNodes:   set("function_call_expression", "member_call_expression"),
	},
	"rb": {
		LangFn: wrap(tsrb.Language),
		SymbolKinds: kinds(
			"class", "class",
			"module", "module",
			"method", "method",
			"singleton_method", "method",
		),
		ImportNodes:  set("call"),
		CallNodes:    set("call"),
		RubyRequires: true,
	},
	"kt": {
		LangFn: wrap(tskt.GetLanguage),
		SymbolKinds: kinds(
			"class_declaration", "class",
			"object_declaration", "object",
			"function_declaration", "function",
		),
		ImportNodes: set("import_header"),
		CallNodes:   set("call_expression"),
	},
}

// GrammarFor returns the rule for a language key, or false if unsupported.
func GrammarFor(lang string) (LangRule, bool) {
	r, ok := grammarRegistry[lang]
	return r, ok
}
