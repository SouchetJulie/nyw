//go:build tool_gotreesitter

package main

import (
	"fmt"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

func init() {
	runtimes["gotreesitter"] = func() runtime { return &gtsRuntime{parsers: map[string]*gtsParser{}} }
}

type gtsParser struct {
	lang   *gotreesitter.Language
	parser *gotreesitter.Parser
}

type gtsRuntime struct{ parsers map[string]*gtsParser }

func (*gtsRuntime) name() string { return "gotreesitter" }

func (r *gtsRuntime) parse(lang string, src []byte) (*cnode, error) {
	p, ok := r.parsers[lang]
	if !ok {
		entry := grammars.DetectLanguageByName(lang)
		if entry == nil {
			return nil, fmt.Errorf("gotreesitter: no grammar %q", lang)
		}
		l := entry.Language()
		p = &gtsParser{lang: l, parser: gotreesitter.NewParser(l)}
		r.parsers[lang] = p
	}
	tree, err := p.parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("gotreesitter: %w", err)
	}
	defer tree.Release()
	return gtsConvert(tree.RootNode(), p.lang, nil, ""), nil
}

func gtsConvert(n *gotreesitter.Node, lang *gotreesitter.Language, parent *cnode, field string) *cnode {
	c := &cnode{
		kind:     n.Type(lang),
		field:    field,
		start:    n.StartByte(),
		end:      n.EndByte(),
		startRow: int(n.StartPoint().Row),
		endRow:   int(n.EndPoint().Row),
		bad:      n.IsError() || n.IsMissing(),
		parent:   parent,
	}
	for i := 0; i < n.ChildCount(); i++ {
		if ch := n.Child(i); ch != nil {
			c.children = append(c.children, gtsConvert(ch, lang, c, n.FieldNameForChild(i, lang)))
		}
	}
	return c
}
