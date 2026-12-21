package main

// Definition rules, by node kind, for the tree-sitter grammars. They are
// nyw's own: the tags queries shipped with the libraries missed Go
// const/var and TypeScript arrow functions (first test, RESULTS.md).

type defRule struct {
	kind string // label in the output
	// where, if set, must accept the node (for example: not inside a function).
	where func(n *cnode) bool
}

var defRules = map[string]map[string]defRule{
	"go": {
		"function_declaration": {kind: "function"},
		"method_declaration":   {kind: "method"},
		"type_spec":            {kind: "type"},
		"type_alias":           {kind: "type"},
		"const_spec":           {kind: "const", where: outsideFunc},
		"var_spec":             {kind: "var", where: outsideFunc},
	},
	"python": {
		"function_definition": {kind: "function"},
		"class_definition":    {kind: "class"},
		// Module or class attribute: handled by pyAssignment.
	},
	"typescript": jsRules(true),
	"javascript": jsRules(false),
	"java": {
		"class_declaration":           {kind: "class"},
		"interface_declaration":       {kind: "type"},
		"enum_declaration":            {kind: "type"},
		"record_declaration":          {kind: "type"},
		"annotation_type_declaration": {kind: "type"},
		"method_declaration":          {kind: "method"},
		"constructor_declaration":     {kind: "method"},
		"enum_constant":               {kind: "const"},
		// Fields: handled by declarators.
	},
	"rust": {
		"function_item":           {kind: "function"},
		"function_signature_item": {kind: "function"},
		"struct_item":             {kind: "type"},
		"enum_item":               {kind: "type"},
		"union_item":              {kind: "type"},
		"trait_item":              {kind: "type"},
		"type_item":               {kind: "type"},
		"const_item":              {kind: "const"},
		"static_item":             {kind: "const"},
		"macro_definition":        {kind: "macro"},
		"mod_item":                {kind: "module"},
	},
}

func jsRules(ts bool) map[string]defRule {
	r := map[string]defRule{
		"function_declaration":           {kind: "function"},
		"generator_function_declaration": {kind: "function"},
		"class_declaration":              {kind: "class"},
		"method_definition":              {kind: "method"},
	}
	if ts {
		r["abstract_class_declaration"] = defRule{kind: "class"}
		r["interface_declaration"] = defRule{kind: "type"}
		r["type_alias_declaration"] = defRule{kind: "type"}
		r["enum_declaration"] = defRule{kind: "type"}
		r["public_field_definition"] = defRule{kind: "field"}
		r["function_signature"] = defRule{kind: "function"}
	} else {
		r["field_definition"] = defRule{kind: "field"}
	}
	return r
}

func outsideFunc(n *cnode) bool {
	for p := n.parent; p != nil; p = p.parent {
		switch p.kind {
		case "function_declaration", "method_declaration", "func_literal":
			return false
		}
	}
	return true
}

// treeDefs walks the tree and returns every definition, nested ones included.
func treeDefs(lang string, root *cnode, src []byte) []Def {
	rules := defRules[lang]
	var defs []Def
	add := func(n *cnode, name *cnode, kind string) {
		if name != nil && name.end > name.start {
			defs = append(defs, Def{Name: name.text(src), Kind: kind, Start: n.startRow + 1, End: n.endRow + 1})
		}
	}
	var walk func(n *cnode)
	walk = func(n *cnode) {
		if r, ok := rules[n.kind]; ok && (r.where == nil || r.where(n)) {
			names := n.childrenByField("name")
			if len(names) == 0 && n.kind == "field_definition" {
				names = n.childrenByField("property")
			}
			for _, name := range names {
				add(n, name, r.kind)
			}
		}
		switch {
		case n.kind == "variable_declarator" && topLevelJS(n):
			// const f = () => … ; const x = …
			for _, name := range n.childrenByField("name") {
				if name.kind == "identifier" {
					add(n, name, "variable")
				}
			}
		case lang == "java" && n.kind == "field_declaration":
			for _, d := range n.childrenByField("declarator") {
				for _, name := range d.childrenByField("name") {
					add(n, name, "field")
				}
			}
		case lang == "python" && n.kind == "assignment" && pyAttribute(n):
			for _, left := range n.childrenByField("left") {
				if left.kind == "identifier" {
					add(n, left, "variable")
				}
			}
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(root)
	return defs
}

// topLevelJS accepts a JS/TS declarator directly in the module, exported or not.
func topLevelJS(n *cnode) bool {
	p := n.parent
	if p == nil || (p.kind != "lexical_declaration" && p.kind != "variable_declaration") {
		return false
	}
	p = p.parent
	if p != nil && p.kind == "export_statement" {
		p = p.parent
	}
	return p != nil && p.kind == "program"
}

// pyAttribute accepts an assignment at module level or in a class body.
func pyAttribute(n *cnode) bool {
	stmt := n.parent
	if stmt == nil || stmt.kind != "expression_statement" || stmt.parent == nil {
		return false
	}
	switch p := stmt.parent; p.kind {
	case "module":
		return true
	case "block":
		return p.parent != nil && p.parent.kind == "class_definition"
	}
	return false
}

// innermost returns, for each changed line, the smallest definition that
// contains it. A change inside a method names the method, not its class.
func innermost(defs []Def, ranges []lineRange) []Def {
	var out []Def
	seen := map[int]bool{}
	for _, r := range ranges {
		for line := r.start; line <= r.end; line++ {
			best := -1
			for i, d := range defs {
				if d.Start <= line && line <= d.End && (best < 0 || d.End-d.Start < defs[best].End-defs[best].Start) {
					best = i
				}
			}
			if best >= 0 && !seen[best] {
				seen[best] = true
				out = append(out, defs[best])
			}
		}
	}
	return out
}
