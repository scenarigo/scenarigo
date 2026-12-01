package lsp

import (
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/lexer"

	"github.com/scenarigo/scenarigo/internal/lsp/yamlutil"
)

// yttFillsValue reports whether ytt provides the value of mv. In a ytt
// template, "title: #@ params.title" is a key with a null value followed by
// an annotation comment that ytt evaluates into the value, so the null is not
// what scenarigo will read.
func yttFillsValue(text string, mv *ast.MappingValueNode) bool {
	if _, ok := mv.Value.(*ast.NullNode); !ok {
		return false
	}
	tok := mv.Key.GetToken()
	if tok == nil {
		return false
	}
	lines, l := linesOf(text), tok.Position.Line-1
	line := lines.text(text, l)
	start := lines.byteColumn(text, l, tok.Position.Column-1)
	rest, ok := strings.CutPrefix(strings.TrimLeft(line[start:], `"'`), tok.Value)
	if !ok {
		return false // an unusual key, such as one with escapes: keep checking
	}
	rest = strings.TrimLeft(rest, `"'`)
	rest, ok = strings.CutPrefix(strings.TrimLeft(rest, " \t"), ":")
	if !ok {
		return false
	}
	return strings.HasPrefix(strings.TrimLeft(rest, " \t"), "#@")
}

// configYTT is what scenarigo.yaml says of ytt (input.yaml.ytt.enabled).
type configYTT int

const (
	yttDisabled configYTT = iota
	yttEnabled
	// yttUnknown is a scenarigo.yaml that mentions ytt and that the server
	// cannot read as the loader does: it may enable ytt.
	yttUnknown
)

// configYTT reads for ytt the scenarigo.yaml of every workspace folder that
// contains the file at path, and of the folder of the request. While ytt is
// enabled, the default files and the overlays a ytt/v1 document lists can
// change a scenario without annotations, also one of an inner folder that
// uses another scenarigo.yaml.
func (s *Server) configYTT(path string) configYTT {
	roots := []string{}
	for _, f := range s.containingFolders(path) {
		roots = append(roots, folderPath(f))
	}
	if r := folderPath(s.rootURI); r != "" && !slices.Contains(roots, r) {
		roots = append(roots, r)
	}
	read := yttDisabled
	for _, root := range roots {
		text, _, ok := s.readConfigTextAt(root)
		if !ok {
			continue
		}
		switch configYTTOf(text) {
		case yttEnabled:
			return yttEnabled
		case yttUnknown:
			read = yttUnknown
		case yttDisabled:
		}
	}
	return read
}

// configYTTOf reads the text of a scenarigo.yaml for ytt, with the parser and
// the view that read scenarios, and not with the loader: go-yaml writes the
// aliases of protocol options out in full, and copies what merge keys bring
// over the whole document, before it fills a struct. Like the loader, it
// takes a configuration of one document: every document of a file can merge
// what the ones before it hold. A configuration with an alias is out of
// scope: the loader resolves an alias by the order in which it decodes the
// fields of its type, not by the text, and expands it without a bound.
func configYTTOf(text string) configYTT {
	read := yttUnknown
	if parsed := yamlutil.Parse(text); parsed != nil && parsed.File != nil && len(parsed.File.Docs) == 1 && !hasAlias(parsed.File.Docs[0]) {
		for v, d := range yamlDocuments(parsed.File) {
			read = v.readYTT(d.Body)
		}
	}
	if read == yttUnknown && !mentionsYTT(text) {
		return yttDisabled
	}
	return read
}

// readYTT reads input.yaml.ytt.enabled of a configuration document: a scalar
// other than false, null and the empty string enables ytt, which only refuses
// more where the loader rejects the value. The keys are read as the loader
// decodes them: a key under "?", a tag or an anchor names the key it
// resolves to, and a tagged merge key merges.
func (v *yamlView) readYTT(body ast.Node) configYTT {
	node := body
	for _, key := range []string{"input", "yaml", "ytt", "enabled"} {
		node = v.configEntryValue(node, key)
	}
	enabled := v.stringValue(node)
	switch {
	case enabled != "" && !strings.EqualFold(enabled, "false"):
		return yttEnabled
	case v.cutShort:
		return yttUnknown
	default:
		return yttDisabled
	}
}

// configEntryValue returns the value of key in the mapping node, with what
// its merge keys bring, the one written last first, or nil.
func (v *yamlView) configEntryValue(node ast.Node, key string) ast.Node {
	for _, mv := range v.expandWith(node, map[ast.Node]bool{}, ast.MapKeyNode.IsMergeKey) {
		if mv.Key != nil && v.configKeyName(mv.Key) == key {
			return mv.Value
		}
	}
	return nil
}

// configKeyName returns the name the loader decodes a mapping key to.
func (v *yamlView) configKeyName(key ast.MapKeyNode) string {
	node := ast.Node(key)
	for range maxAliasDepth {
		k, ok := v.unwrap(node).(*ast.MappingKeyNode)
		if !ok {
			break
		}
		node = k.Value
	}
	return v.stringValue(node)
}

// mentionsYTT reports whether text mentions ytt, also through the escapes
// of a quoted key such as "\x79tt".
func mentionsYTT(text string) bool {
	if strings.Contains(text, "ytt") {
		return true
	}
	for _, tk := range lexer.Tokenize(text) {
		if strings.Contains(tk.Value, "ytt") {
			return true
		}
	}
	return false
}
