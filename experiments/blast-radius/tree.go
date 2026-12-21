package main

import (
	"fmt"
	"sort"
	"strings"
)

// cnode is a syntax tree node, the same for every runtime, so that the rules
// below do not depend on the parser library. Rows are 0-based.
type cnode struct {
	kind, field      string
	start, end       uint32 // bytes
	startRow, endRow int
	bad              bool // ERROR or MISSING node
	parent           *cnode
	children         []*cnode
}

// runtime is a parser library.
type runtime interface {
	name() string
	parse(lang string, src []byte) (*cnode, error)
}

// runtimes holds the parser libraries compiled into this binary (build tags).
var runtimes = map[string]func() runtime{}

func newRuntime(name string) (runtime, error) {
	f, ok := runtimes[name]
	if !ok {
		names := make([]string, 0, len(runtimes))
		for n := range runtimes {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("runtime %q not compiled in, available: %s", name, strings.Join(names, ", "))
	}
	return f(), nil
}

// firstError returns the first ERROR or MISSING node in source order.
func firstError(n *cnode) *cnode {
	if n.bad {
		return n
	}
	for _, c := range n.children {
		if e := firstError(c); e != nil {
			return e
		}
	}
	return nil
}

// deepest returns the smallest node that covers [start, end).
func deepest(n *cnode, start, end uint32) *cnode {
	for _, c := range n.children {
		if c.start <= start && end <= c.end && c.end > c.start {
			return deepest(c, start, end)
		}
	}
	return n
}

// nonCode tells whether a node lies in a comment or a string, outside any
// interpolation such as `${x}` or f"{x}".
func nonCode(n *cnode) bool {
	for ; n != nil; n = n.parent {
		k := n.kind
		switch {
		case k == "template_substitution" || k == "interpolation" || k == "string_interpolation":
			return false
		case strings.Contains(k, "comment"), strings.Contains(k, "string"), k == "text_block", k == "char_literal":
			return true
		}
	}
	return false
}

func (n *cnode) childrenByField(field string) []*cnode {
	var out []*cnode
	for _, c := range n.children {
		if c.field == field {
			out = append(out, c)
		}
	}
	return out
}

func (n *cnode) text(src []byte) string { return string(src[n.start:n.end]) }

// lineStarts returns the byte offset of each line (index 0 is line 1).
func lineStarts(src []byte) []int {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func isWordByte(b byte) bool {
	return b == '_' || b == '$' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// wordOffsets returns the offsets of whole-word occurrences of name in line.
func wordOffsets(line []byte, name string) []int {
	var offs []int
	for i := 0; ; {
		j := strings.Index(string(line[i:]), name)
		if j < 0 {
			return offs
		}
		p := i + j
		end := p + len(name)
		if (p == 0 || !isWordByte(line[p-1])) && (end == len(line) || !isWordByte(line[end])) {
			offs = append(offs, p)
		}
		i = p + 1
	}
}
