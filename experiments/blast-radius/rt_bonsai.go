//go:build tool_bonsai

package main

import (
	"fmt"

	"github.com/msuozzo/bonsai"
	bonsaigo "github.com/msuozzo/bonsai/bonsai-go"
	bonsaijava "github.com/msuozzo/bonsai/bonsai-java"
	bonsaijavascript "github.com/msuozzo/bonsai/bonsai-javascript"
	bonsaipython "github.com/msuozzo/bonsai/bonsai-python"
	bonsairust "github.com/msuozzo/bonsai/bonsai-rust"
	bonsaitypescript "github.com/msuozzo/bonsai/bonsai-typescript"
)

func init() {
	runtimes["bonsai"] = func() runtime { return &bonsaiRuntime{parsers: map[string]*bonsai.Parser{}} }
}

var bonsaiLangs = map[string]func() *bonsai.Parser{
	"go":         bonsaigo.NewParser,
	"python":     bonsaipython.NewParser,
	"typescript": bonsaitypescript.NewParser,
	"javascript": bonsaijavascript.NewParser,
	"java":       bonsaijava.NewParser,
	"rust":       bonsairust.NewParser,
}

type bonsaiRuntime struct{ parsers map[string]*bonsai.Parser }

func (*bonsaiRuntime) name() string { return "bonsai" }

func (r *bonsaiRuntime) parse(lang string, src []byte) (*cnode, error) {
	p, ok := r.parsers[lang]
	if !ok {
		f, ok := bonsaiLangs[lang]
		if !ok {
			return nil, fmt.Errorf("bonsai: no grammar %q", lang)
		}
		p = f()
		r.parsers[lang] = p
	}
	root, err := p.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("bonsai: %w", err)
	}
	return bonsaiConvert(root, nil), nil
}

func bonsaiConvert(n *bonsai.Node, parent *cnode) *cnode {
	c := &cnode{
		kind:     n.Kind,
		field:    n.Field,
		start:    n.StartByte,
		end:      n.EndByte,
		startRow: int(n.StartPoint.Row),
		endRow:   int(n.EndPoint.Row),
		bad:      n.IsError || n.IsMissing,
		parent:   parent,
	}
	for _, ch := range n.Children {
		c.children = append(c.children, bonsaiConvert(ch, c))
	}
	return c
}
