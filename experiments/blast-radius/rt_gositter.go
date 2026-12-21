//go:build tool_gositter

package main

import (
	"fmt"

	"github.com/dobbo-ca/gositter"
	"github.com/dobbo-ca/gositter/grammars/golang"
	"github.com/dobbo-ca/gositter/grammars/java"
	"github.com/dobbo-ca/gositter/grammars/javascript"
	"github.com/dobbo-ca/gositter/grammars/python"
	"github.com/dobbo-ca/gositter/grammars/rust"
	"github.com/dobbo-ca/gositter/grammars/typescript"
)

func init() {
	runtimes["gositter"] = func() runtime { return &gositterRuntime{parsers: map[string]*gositter.Parser{}} }
}

var gositterLangs = map[string]func() *gositter.Language{
	"go":         golang.Language,
	"python":     python.Language,
	"typescript": typescript.Language,
	"javascript": javascript.Language,
	"java":       java.Language,
	"rust":       rust.Language,
}

type gositterRuntime struct{ parsers map[string]*gositter.Parser }

func (*gositterRuntime) name() string { return "gositter" }

func (r *gositterRuntime) parse(lang string, src []byte) (*cnode, error) {
	p, ok := r.parsers[lang]
	if !ok {
		l, ok := gositterLangs[lang]
		if !ok {
			return nil, fmt.Errorf("gositter: no grammar %q", lang)
		}
		p = gositter.NewParser()
		if err := p.SetLanguage(l()); err != nil {
			return nil, fmt.Errorf("gositter: %w", err)
		}
		r.parsers[lang] = p
	}
	tree := p.Parse(src)
	if tree == nil {
		return nil, fmt.Errorf("gositter: no tree")
	}
	// The tree is valid until the next Parse: convert it now.
	return gositterConvert(tree.RootNode(), nil, ""), nil
}

func gositterConvert(n gositter.Node, parent *cnode, field string) *cnode {
	c := &cnode{
		kind:     n.Kind(),
		field:    field,
		start:    n.StartByte(),
		end:      n.EndByte(),
		startRow: int(n.StartPosition().Row),
		endRow:   int(n.EndPosition().Row),
		bad:      n.IsError() || n.IsMissing(),
		parent:   parent,
	}
	for i := uint32(0); i < n.ChildCount(); i++ {
		c.children = append(c.children, gositterConvert(n.Child(i), c, n.FieldNameForChild(i)))
	}
	return c
}
