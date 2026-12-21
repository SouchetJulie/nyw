package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"
)

// MaxFileSize bounds a configuration file: the file may come from an
// untrusted change, and nothing legitimate comes near this size.
const MaxFileSize = 64 << 10

// Secrets are refused in files: API keys come from the environment only.
var (
	secretKey   = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|passwd|credential|private[_-]?key|(^|_)token$|^auth)`)
	secretValue = regexp.MustCompile(`^(sk-|ghp_|gho_|ghs_|github_pat_|xox[abp]-|AKIA[0-9A-Z]{12})`)
)

// file is one configuration file, decoded.
type file struct {
	entries []entry
	extends []extendRef
}

// extendRef is one item of the extends list.
type extendRef struct {
	path   string // set for a file
	url    string // set for a URL
	sha256 string // expected digest of a URL's content
	line   int
}

// decodeFile decodes a configuration file. label names it in origins and
// errors; extends tells whether the file may extend others.
func decodeFile(data []byte, label string, source Source, extends bool) (file, error) {
	if len(data) > MaxFileSize {
		return file{}, fmt.Errorf("%s: larger than %d bytes", label, MaxFileSize)
	}

	doc, err := loadDocument(data)
	if err != nil {
		return file{}, fmt.Errorf("%s: %w", label, err)
	}

	if doc == nil {
		return file{}, nil // empty, or only comments
	}

	d := decoder{label: label, source: source}

	root := doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}

	switch {
	case root.Kind == yaml.ScalarNode && root.ShortTag() == "!!null":
		return file{}, nil // only comments
	case root.Kind != yaml.MappingNode:
		return file{}, d.errorf(root, "the file must be a mapping of keys to values")
	}

	if err := d.refuseAliases(root); err != nil {
		return file{}, err
	}

	var f file

	d.mapping(root, nil, func(key string, value *yaml.Node) bool {
		if key != "extends" {
			return false
		}

		if !extends {
			d.fail(value, "extends: only the repository file may extend others")
		} else {
			f.extends = d.extendsList(value)
		}

		return true
	})

	f.entries = d.entries

	return f, errors.Join(d.errs...)
}

// loadDocument reads the only YAML document of data, or nil if there is none.
func loadDocument(data []byte) (*yaml.Node, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}

	var doc yaml.Node
	if err := loader.Load(&doc); errors.Is(err, io.EOF) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}

	var extra yaml.Node
	if err := loader.Load(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("only one YAML document is allowed")
	}

	return &doc, nil
}

type decoder struct {
	label   string
	source  Source
	entries []entry
	errs    []error
}

func (d *decoder) errorf(n *yaml.Node, format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", d.label, n.Line, fmt.Sprintf(format, args...))
}

func (d *decoder) fail(n *yaml.Node, format string, args ...any) {
	d.errs = append(d.errs, d.errorf(n, format, args...))
}

// refuseAliases rejects anchors and aliases: their expansion limits do not
// apply to nodes, and a configuration file has no use for them.
func (d *decoder) refuseAliases(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return d.errorf(n, "anchors and aliases are not allowed")
	}

	for _, child := range n.Content {
		if err := d.refuseAliases(child); err != nil {
			return err
		}
	}

	return nil
}

// mapping walks a mapping node at path. special handles top-level keys
// that are not settings and reports whether it did.
func (d *decoder) mapping(n *yaml.Node, path []string, special func(string, *yaml.Node) bool) {
	seen := map[string]bool{}

	for i := 0; i+1 < len(n.Content); i += 2 {
		keyNode, value := n.Content[i], n.Content[i+1]

		if keyNode.Kind != yaml.ScalarNode {
			d.fail(keyNode, "keys must be plain strings")

			continue
		}

		key := keyNode.Value
		full := append(append([]string{}, path...), key)
		name := keyString(full)

		if seen[key] {
			d.fail(keyNode, "%s: duplicate key", name)

			continue
		}

		seen[key] = true

		if wildcard(full) {
			if err := mapKey(key); err != nil {
				d.fail(keyNode, "%s: %v", name, err)

				continue
			}
		}

		if special != nil && special(key, value) {
			continue
		}

		s, section := lookup(full)

		switch {
		case s != nil:
			d.leaf(s, full, value)
		case section && value.Kind == yaml.MappingNode:
			d.mapping(value, full, nil)
		case section:
			d.fail(value, "%s: expected a mapping", name)
		case secretKey.MatchString(key):
			d.fail(keyNode, "%s: secrets are not allowed in a file; API keys are read from the environment only", name)
		default:
			d.fail(keyNode, "%s: unknown key", name)
		}
	}
}

// leaf converts the value of a setting.
func (d *decoder) leaf(s *setting, path []string, n *yaml.Node) {
	name := keyString(path)

	if s.notInRepo && (d.source == SourceRepo || d.source == SourceExtended) {
		// In CI, the repository file is read from the base itself.
		d.fail(n, "%s: set it with a flag, the environment or the user settings, not in the repository", name)

		return
	}

	v, err := d.convert(s, n)
	if err == nil {
		err = s.check(v)
	}

	if err != nil {
		d.fail(n, "%s: %v", name, err)

		return
	}

	d.entries = append(d.entries, entry{
		path:   path,
		set:    s,
		value:  v,
		origin: Origin{Source: d.source, Where: d.label + ":" + strconv.Itoa(n.Line)},
	})
}

func (d *decoder) convert(s *setting, n *yaml.Node) (any, error) {
	if s.kind == kindList {
		if n.Kind != yaml.SequenceNode {
			return nil, errors.New("expected a list")
		}

		items := make([]string, 0, len(n.Content))

		for _, item := range n.Content {
			text, err := d.text(item)
			if err != nil {
				return nil, err
			}

			items = append(items, text)
		}

		return items, nil
	}

	if n.Kind != yaml.ScalarNode {
		return nil, errors.New("expected a single value")
	}

	tag := n.ShortTag()

	switch s.kind {
	case kindInt:
		if tag != "!!int" {
			return nil, errors.New("not a whole number")
		}

		v, err := strconv.ParseInt(strings.ReplaceAll(n.Value, "_", ""), 0, strconv.IntSize)
		if err != nil {
			return nil, errors.New("not a whole number")
		}

		return int(v), nil
	case kindFloat:
		if tag != "!!int" && tag != "!!float" {
			return nil, errors.New("not a number")
		}

		return parseText(kindFloat, strings.ReplaceAll(n.Value, "_", ""))
	case kindString, kindDuration:
		text, err := d.text(n)
		if err != nil {
			return nil, err
		}

		return parseText(s.kind, text)
	case kindList:
	}

	return nil, fmt.Errorf("unknown kind %d", s.kind)
}

// text returns a string scalar, refusing anything that looks like a secret.
func (d *decoder) text(n *yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		return "", errors.New("expected text")
	}

	if secretValue.MatchString(strings.TrimSpace(n.Value)) {
		return "", errors.New("looks like a secret; API keys are read from the environment only")
	}

	return n.Value, nil
}

// extendsList reads the extends key: a list of {path} or {url, sha256}.
func (d *decoder) extendsList(n *yaml.Node) []extendRef {
	if n.Kind != yaml.SequenceNode {
		d.fail(n, "extends: expected a list")

		return nil
	}

	refs := make([]extendRef, 0, len(n.Content))

	for _, item := range n.Content {
		ref, err := d.extendRef(item)
		if err != nil {
			d.fail(item, "extends: %v", err)

			continue
		}

		refs = append(refs, ref)
	}

	return refs
}

func (d *decoder) extendRef(n *yaml.Node) (extendRef, error) {
	if n.Kind != yaml.MappingNode {
		return extendRef{}, errors.New(`each item needs "path", or "url" and "sha256"`)
	}

	ref := extendRef{line: n.Line}

	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i].Value, n.Content[i+1]

		text, err := d.text(value)
		if err != nil {
			return extendRef{}, fmt.Errorf("%s: %w", key, err)
		}

		switch key {
		case "path":
			ref.path = text
		case "url":
			ref.url = text
		case "sha256":
			ref.sha256 = strings.ToLower(strings.TrimSpace(text))
		default:
			return extendRef{}, fmt.Errorf("%s: unknown key", key)
		}
	}

	switch {
	case (ref.path == "") == (ref.url == ""):
		return extendRef{}, errors.New(`each item needs either "path" or "url"`)
	case ref.path != "" && ref.sha256 != "":
		return extendRef{}, errors.New(`"sha256" goes with "url" only`)
	case ref.url != "" && !isSHA256(ref.sha256):
		return extendRef{}, errors.New(`"url" needs "sha256", the hex SHA-256 of the file`)
	}

	return ref, nil
}

// MaxMapKeyLength bounds a free key such as a model name in pricing.
const MaxMapKeyLength = 100

// wildcard tells whether the last element of path is a free map key.
func wildcard(path []string) bool {
	for _, s := range settings {
		if len(path) <= len(s.path) && s.path[len(path)-1] == "*" && matches(s.path[:len(path)], path) {
			return true
		}
	}

	return false
}

// mapKey checks a free key, which config show prints on one line.
func mapKey(key string) error {
	if key == "" || len(key) > MaxMapKeyLength {
		return fmt.Errorf("must have 1 to %d characters", MaxMapKeyLength)
	}

	for _, r := range key {
		if !unicode.IsPrint(r) {
			return errors.New("must contain printable characters only")
		}
	}

	return nil
}

func isSHA256(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}
