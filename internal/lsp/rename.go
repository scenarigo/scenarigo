package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml/ast"

	tmplast "github.com/scenarigo/scenarigo/template/ast"
)

// Rename of vars, secrets and step ids.
//
// The edits replace the name in every declaration of the YAML document and
// in every range textDocument/references finds in it. A rename that could
// leave a reference behind or change another name is refused rather than
// applied:
//   - references are found by scanning the text, so they are checked against
//     the template parser, and a name used as an index (vars["user"]) is
//     refused;
//   - a name declared through an alias or a merge key is declared somewhere
//     the rename does not edit, and a declaration under an anchor that an
//     alias reuses would change what the alias brings too;
//   - a YAML document that an alias links with another document of the file
//     shares names with it that a rename of one document would miss;
//   - a file with ytt annotations is not renamed, nor any file of a
//     workspace folder, inner folders included, while its scenarigo.yaml
//     enables ytt, or mentions it where the server cannot read whether it
//     does: ytt can fill in or overlay names, step ids and includes;
//   - names that other files can use are not renamed from one file: names of
//     a configuration file, names scenarigo.yaml also defines, the vars of a
//     scenario that includes another one, and the names of a scenario that
//     another one includes.

// codeRequestFailed is the LSP error code for a valid request that failed.
const codeRequestFailed = -32803

// renameKeywords are words the template scanner does not read as names.
var renameKeywords = []string{"nil", "defined"}

// yamlKeywords are words YAML reads as a bool or null in any of their
// spellings (True, NULL), so they cannot be a key or an id.
var yamlKeywords = []string{"true", "false", "null"}

// validName reports whether a template can refer to name after a dot and
// YAML reads it as a string.
func validName(name string) bool {
	if name == "" || slices.Contains(renameKeywords, name) ||
		slices.ContainsFunc(yamlKeywords, func(k string) bool { return strings.EqualFold(k, name) }) {
		return false
	}
	for i, r := range name {
		if r == '$' || (i == 0 && !isNameStart(r)) || !isNamePart(r) {
			return false
		}
	}
	return true
}

type renamePlan struct {
	root, name string
	target     Range   // the name under the cursor
	ranges     []Range // the names to replace
	declared   map[string]bool
	used       map[string]bool // names of the namespace the templates refer to
}

func (s *Server) handlePrepareRename(req *Request) {
	var params PrepareRenameParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.sendResponse(req.ID, nil, invalidParams("prepareRename", err))
		return
	}
	doc := s.docs.Get(params.TextDocument.URI)
	if doc == nil {
		s.sendResponse(req.ID, nil, nil)
		return
	}
	plan, err := s.planRename(doc, s.decodePosition(doc.Text, params.Position))
	switch {
	case err != nil:
		s.sendResponse(req.ID, nil, &ResponseError{Code: codeRequestFailed, Message: err.Error()})
	case plan == nil:
		s.sendResponse(req.ID, nil, nil)
	default:
		s.sendResponse(req.ID, PrepareRenameResult{Range: s.encodeRange(doc.Text, plan.target), Placeholder: plan.name}, nil)
	}
}

func (s *Server) handleRename(req *Request) {
	var params RenameParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.sendResponse(req.ID, nil, invalidParams("rename", err))
		return
	}
	doc := s.docs.Get(params.TextDocument.URI)
	if doc == nil {
		s.sendResponse(req.ID, nil, &ResponseError{Code: codeRequestFailed, Message: "the document is not open"})
		return
	}
	if !isScenarigoDocument(doc) {
		s.sendResponse(req.ID, nil, nil) // stay silent on YAML that is not scenarigo's
		return
	}
	plan, err := s.planRename(doc, s.decodePosition(doc.Text, params.Position))
	if err == nil && plan == nil {
		err = errors.New("there is no variable, secret or step id to rename here")
	}
	if err == nil {
		err = plan.check(params.NewName)
	}
	if err != nil {
		s.sendResponse(req.ID, nil, &ResponseError{Code: codeRequestFailed, Message: err.Error()})
		return
	}
	edits := make([]TextEdit, 0, len(plan.ranges))
	for _, r := range plan.ranges {
		edits = append(edits, TextEdit{Range: s.encodeRange(doc.Text, r), NewText: params.NewName})
	}
	s.sendResponse(req.ID, WorkspaceEdit{Changes: map[string][]TextEdit{doc.URI: edits}}, nil)
}

// check validates the new name.
func (p *renamePlan) check(newName string) error {
	if !validName(newName) {
		return fmt.Errorf("%q is not a valid name: use letters, digits, - and _, starting with a letter, and not true, false, nil, null or defined", newName)
	}
	if newName != p.name && p.declared[newName] {
		return fmt.Errorf("%s.%s is already defined in this scenario or scenarigo.yaml", p.root, newName)
	}
	if newName != p.name && p.used[newName] {
		// A template that tests it with ?? or defined() would change meaning.
		return fmt.Errorf("%s.%s is already used in a template of this scenario", p.root, newName)
	}
	return nil
}

// renameDoc is a YAML document of the file, with its kind and the lines it
// spans.
type renameDoc struct {
	node        ast.Node                // the body as written
	body        []*ast.MappingValueNode // the entries of the body, merge keys expanded
	index       int                     // the index of the document in the file
	version     string
	first, last int // 0-based lines; last is -1 for the last document
}

func (d renameDoc) contains(line int) bool {
	return line >= d.first && (d.last < 0 || line <= d.last)
}

// planRename finds the symbol at pos and every range to replace in the YAML
// document at pos. It returns nil without an error when there is nothing to
// rename at pos, and an error when a rename would be incomplete.
func (s *Server) planRename(doc *document, pos Position) (*renamePlan, error) {
	if doc.Parsed == nil || doc.Parsed.File == nil || doc.Parsed.Text != doc.Text {
		return nil, nil //nolint:nilnil // nothing to rename in text that does not parse
	}
	if !isScenarigoDocument(doc) {
		return nil, nil //nolint:nilnil // not a scenarigo file
	}
	lines := newLineIndex(doc.Text)
	d, v := renameDocAt(doc, pos.Line)
	if d.body == nil || d.version == yttSchemaVersion {
		return nil, nil //nolint:nilnil // nothing to rename
	}
	sym, ok := renameTarget(doc, lines, d, pos)
	if !ok {
		return nil, nil //nolint:nilnil // nothing to rename
	}
	root, name := sym.root, sym.name
	if strings.Contains(doc.Text, "#@") {
		// As in the template diagnostics: what ytt fills in is not in this text.
		return nil, fmt.Errorf("cannot rename %s.%s: the file has ytt annotations (#@), which can fill in names, step ids and includes that the rename cannot see", root, name)
	}
	if err := s.yttRefusal(uriToPath(doc.URI), root, name); err != nil {
		return nil, err
	}
	if d.version == configSchemaVersion {
		return nil, fmt.Errorf("cannot rename %s.%s: the names of a configuration file can be used by every scenario", root, name)
	}
	if s.rootURI == "" {
		return nil, fmt.Errorf("cannot rename %s.%s: without a workspace root, the scenarios that include this one cannot be checked", root, name)
	}
	if !s.inIncludeRoot(uriToPath(doc.URI)) {
		return nil, fmt.Errorf("cannot rename %s.%s: the file is outside the workspace root, where the scenarios that include it cannot be checked", root, name)
	}
	if err := s.checkRenameScope(doc, v, lines, d, root, name); err != nil {
		return nil, err
	}
	shared, linked := reusedAnchors(doc.Parsed.File, d.index)
	if linked {
		return nil, fmt.Errorf("cannot rename %s.%s: an alias links this YAML document with another YAML document of the file, which the rename does not edit", root, name)
	}

	config := s.configDefinitions()
	plan := newRenamePlan(doc, v, d, sym, config)

	// Declarations, then the references the text scan finds.
	direct := map[*ast.MappingValueNode]bool{}
	for _, decl := range declarations(doc.Text, lines, d, root) {
		if decl.name == name {
			plan.ranges = appendRange(plan.ranges, decl.rng)
			direct[decl.node] = true
		}
	}
	for _, mv := range resolvedDeclarations(v, d, root, name) {
		if !direct[mv] {
			return nil, fmt.Errorf("cannot rename %s.%s: it is declared through an alias or merge key", root, name)
		}
	}
	if underReusedAnchor(shared, direct) {
		return nil, fmt.Errorf("cannot rename %s.%s: it is declared under an anchor that an alias reuses, which the rename would change too", root, name)
	}
	for _, r := range templateRefRanges(doc.Text, root, name) {
		if d.contains(r.Start.Line) {
			r.Start.Character += len(root) + 1
			r.End.Character = r.Start.Character + len(name)
			plan.ranges = appendRange(plan.ranges, r)
		}
	}

	if err := s.checkParsedReferences(doc, d, plan); err != nil {
		return nil, err
	}
	if !slices.Contains(plan.ranges, plan.target) {
		return nil, fmt.Errorf("cannot rename %s.%s: the name under the cursor cannot be located for renaming", root, name)
	}
	slices.SortFunc(plan.ranges, compareRanges)
	return plan, nil
}

// newRenamePlan returns a plan for sym, with the names declared in the
// document and scenarigo.yaml and the names the templates refer to.
func newRenamePlan(doc *document, v *yamlView, d renameDoc, sym renameSymbol, config templateDefinitions) *renamePlan {
	plan := &renamePlan{root: sym.root, name: sym.name, target: sym.target, declared: map[string]bool{}, used: map[string]bool{}}
	for _, ref := range scanTemplateRefs(doc.Text) {
		if len(ref.path) >= 2 && ref.path[0] == sym.root && d.contains(ref.line) {
			plan.used[ref.path[1]] = true
		}
	}
	for n := range config.set(sym.root) {
		plan.declared[n] = true
	}
	for _, n := range resolvedNames(v, d, sym.root) {
		plan.declared[n] = true
	}
	return plan
}

// renameDocAt returns the YAML document of the file that contains a line,
// and the view that reads it.
func renameDocAt(doc *document, line int) (renameDoc, *yamlView) {
	starts := docStartLines(doc.Parsed.File)
	i := docIndexAt(starts, line)
	v := documentView(doc.Parsed.File, i)
	node := doc.Parsed.File.Docs[i].Body
	d := renameDoc{node: node, body: v.entries(node), index: i, last: -1}
	if i > 0 {
		d.first = starts[i]
	}
	if i+1 < len(starts) {
		d.last = starts[i+1] - 1
	}
	d.version = v.stringValue(v.entryValue(d.body, "schemaVersion"))
	return d, v
}

// checkParsedReferences checks that every reference the template parser
// sees in the document is among the ranges of the plan.
func (s *Server) checkParsedReferences(doc *document, d renameDoc, plan *renamePlan) error {
	root, name := plan.root, plan.name
	var parsed []Range
	indexed := false
	var discard []Diagnostic
	s.walkTemplates(doc, &discard, templateHooks{
		onPath: nameCollector(root, name, &parsed),
		onIndex: func(r, key string, m valueMap) {
			indexed = indexed || (r == root && key == name)
		},
	})
	if indexed {
		return fmt.Errorf("cannot rename %s.%s: it is also used as %s[%q], which is not renamed", root, name, root, name)
	}
	for _, r := range parsed {
		if d.contains(r.Start.Line) && !slices.Contains(plan.ranges, r) {
			return fmt.Errorf("cannot rename %s.%s: the reference on line %d cannot be located for renaming (a template that spans lines); edit it by hand", root, name, r.Start.Line+1)
		}
	}
	return nil
}

// nameCollector returns an onPath hook that collects the ranges of name in
// the root.name paths.
func nameCollector(root, name string, out *[]Range) func(path []*tmplast.Ident, m valueMap) {
	return func(path []*tmplast.Ident, m valueMap) {
		if len(path) >= 2 && path[0].Name == root && path[1].Name == name {
			start := path[1].NamePos - 1
			*out = append(*out, m.runeRange(start, start+utf8.RuneCountInString(name)))
		}
	}
}

// resolvedNames returns the names a scenario document declares in a
// namespace, aliases and merge keys included.
func resolvedNames(v *yamlView, d renameDoc, root string) []string {
	if root == nsSteps {
		var ids []string
		for _, step := range v.sequence(v.entryValue(d.body, nsSteps)) {
			if id := v.stringValue(v.entryValue(v.entries(step), "id")); id != "" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	names := v.keys(v.entryValue(d.body, root))
	for _, step := range v.sequence(v.entryValue(d.body, nsSteps)) {
		entries := v.entries(step)
		names = append(names, v.keys(v.entryValue(entries, root))...)
		names = append(names, v.keys(v.entryValue(v.entries(v.entryValue(entries, "bind")), root))...)
	}
	return names
}

// resolvedDeclarations returns the entries that declare name in a namespace
// of a scenario document as the loader reads it, through aliases and merge
// keys: the keys of vars or secrets at the top, in steps and in bind, or the
// id entries of the steps.
func resolvedDeclarations(v *yamlView, d renameDoc, root, name string) []*ast.MappingValueNode {
	var out []*ast.MappingValueNode
	keys := func(nodes []ast.Node) {
		for _, node := range nodes {
			for _, mv := range v.entries(node) {
				if mv.Key != nil && keyName(mv.Key) == name {
					out = append(out, mv)
				}
			}
		}
	}
	if root != nsSteps {
		keys(v.entryValues(d.body, []string{root}))
	}
	for _, seq := range v.entryValues(d.body, []string{nsSteps}) {
		for _, step := range v.sequence(seq) {
			entries := v.entries(step)
			if root == nsSteps {
				for _, mv := range entries {
					if mv.Key != nil && keyName(mv.Key) == "id" && v.stringValue(mv.Value) == name {
						out = append(out, mv)
					}
				}
				continue
			}
			keys(v.entryValues(entries, []string{root}))
			for _, bind := range v.entryValues(entries, []string{"bind"}) {
				keys(v.entryValues(v.entries(bind), []string{root}))
			}
		}
	}
	return out
}

// reusedAnchors returns the anchored nodes that the aliases of the document
// at index i of file refer to, and whether an alias links that document with
// another one. An alias refers to the last anchor of its name in its own
// document or in one before it, as yamlDocuments reads them.
func reusedAnchors(file *ast.File, i int) ([]ast.Node, bool) {
	type anchor struct {
		node ast.Node
		doc  int
	}
	anchors := map[string]anchor{}
	var reused []ast.Node
	linked := false
	for j, d := range file.Docs {
		if d.Body == nil {
			continue
		}
		var aliases []string
		ast.Walk(visitFunc(func(n ast.Node) {
			switch n := n.(type) {
			case *ast.AnchorNode:
				if n.Name != nil && n.Value != nil {
					anchors[n.Name.GetToken().Value] = anchor{node: n.Value, doc: j}
				}
			case *ast.AliasNode:
				if n.Value != nil && n.Value.GetToken() != nil {
					aliases = append(aliases, n.Value.GetToken().Value)
				}
			}
		}), d.Body)
		for _, name := range aliases {
			a, ok := anchors[name]
			switch {
			case !ok:
			case a.doc != j:
				linked = linked || j == i || a.doc == i
			case j == i:
				reused = append(reused, a.node)
			}
		}
	}
	return reused, linked
}

// underReusedAnchor reports whether one of the entries is under one of the
// anchored nodes.
func underReusedAnchor(anchored []ast.Node, entries map[*ast.MappingValueNode]bool) bool {
	found := false
	for _, node := range anchored {
		ast.Walk(visitFunc(func(n ast.Node) {
			if mv, ok := n.(*ast.MappingValueNode); ok && entries[mv] {
				found = true
			}
		}), node)
	}
	return found
}

// ownEntries returns the entries written in a mapping node, behind its
// anchor and tag: not those of an alias or a merge key.
func ownEntries(node ast.Node) []*ast.MappingValueNode {
	switch n := unwrapAnchor(node).(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	}
	return nil
}

// unwrapAnchor returns the node behind anchors and tags, but not aliases.
func unwrapAnchor(node ast.Node) ast.Node {
	for {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value
		case *ast.TagNode:
			node = n.Value
		default:
			return node
		}
	}
}

// checkRenameScope refuses names that other files can refer to.
func (s *Server) checkRenameScope(doc *document, v *yamlView, lines lineIndex, d renameDoc, root, name string) error {
	if (root == nsVars || root == nsSecrets) && s.configDefinitions().set(root)[name] {
		return fmt.Errorf("cannot rename %s.%s: scenarigo.yaml also defines it, and other scenarios can use it", root, name)
	}
	for _, step := range v.sequence(v.entryValue(d.body, nsSteps)) {
		entries := v.entries(step)
		include := v.stringValue(v.entryValue(entries, "include"))
		if include == "" {
			continue
		}
		if root == nsVars || root == nsSecrets {
			return fmt.Errorf("cannot rename %s.%s: this scenario includes another scenario (%s), which can use its %s", root, name, include, root)
		}
		// The bind of an include step refers to the steps of the included scenario.
		var found []Range
		var discard []Diagnostic
		c := &templateChecker{
			text: doc.Text, lines: lines, view: v, diags: &discard,
			defs:      newTemplateDefinitions(),
			includers: func() includerScope { return includerScope{defs: newTemplateDefinitions(), complete: true} },
			walked:    map[ast.Node]bool{},
			hooks:     templateHooks{onPath: nameCollector(root, name, &found)},
		}
		c.walkYAML(v.entryValue(entries, "bind"))
		if len(found) > 0 {
			return fmt.Errorf("cannot rename steps.%s: the bind of an include step refers to a step of the included scenario with the same id", name)
		}
	}
	includers, complete := s.directIncluders(uriToPath(doc.URI))
	if len(includers) > 0 {
		rel, err := filepath.Rel(uriToPath(s.rootURI), includers[0])
		if err != nil {
			rel = includers[0]
		}
		return fmt.Errorf("cannot rename %s.%s: %s includes this scenario and can refer to its %s", root, name, rel, root)
	}
	if !complete {
		// A file that could not be read for its includes may include this
		// scenario.
		return fmt.Errorf("cannot rename %s.%s: the workspace could not be fully searched for scenarios that include this one, which can refer to its %s", root, name, root)
	}
	return nil
}

// yttRefusal returns why a rename of root.name in the file at path is refused
// for what scenarigo.yaml says of ytt, or nil.
func (s *Server) yttRefusal(path, root, name string) error {
	switch s.configYTT(path) {
	case yttEnabled:
		return fmt.Errorf("cannot rename %s.%s: scenarigo.yaml enables ytt, and renames are refused in every file of its workspace folder while it does, inner folders included: its default files and ytt/v1 overlays can change the names, step ids and includes of a scenario", root, name)
	case yttUnknown:
		return fmt.Errorf("cannot rename %s.%s: scenarigo.yaml mentions ytt and the server cannot read whether it enables it: the default files and ytt/v1 overlays can change the names, step ids and includes of a scenario", root, name)
	case yttDisabled:
	}
	return nil
}

// inIncludeRoot reports whether path is under the directory that the include
// index of includeEdges(path) walks, with the test it applies to open buffers.
func (s *Server) inIncludeRoot(path string) bool {
	root := s.includeRootOf(path)
	return root != "" && strings.HasPrefix(path, root+string(filepath.Separator))
}

// directIncluders returns the YAML files of the workspace that include the
// file at path, sorted, and whether the includes are complete (see
// includeEdges).
func (s *Server) directIncluders(path string) ([]string, bool) {
	edges, complete := s.includeEdges(path)
	var found []string
	for _, includer := range invertEdges(edges)[path] {
		if includer != path && !slices.Contains(found, includer) {
			found = append(found, includer)
		}
	}
	slices.Sort(found)
	return found, complete
}

// renameSymbol is a vars, secrets or steps name and the range of the name.
type renameSymbol struct {
	root, name string
	target     Range
}

// renameTarget returns the symbol under the cursor.
func renameTarget(doc *document, lines lineIndex, d renameDoc, pos Position) (renameSymbol, bool) {
	if _, inTemplate := getFullTemplateExpr(doc.Text, pos); inTemplate {
		ref, ok := chainAt(doc.Text, pos)
		if !ok || (ref.path[0] != nsVars && ref.path[0] != nsSecrets && ref.path[0] != nsSteps) {
			return renameSymbol{}, false
		}
		root := ref.path[0]
		start := Position{Line: pos.Line, Character: ref.startCol + len(root) + 1}
		end := Position{Line: pos.Line, Character: start.Character + len(ref.path[1])}
		return renameSymbol{root: root, name: ref.path[1], target: Range{Start: start, End: end}}, true
	}
	within := func(r Range) bool {
		return r.Start.Line == pos.Line && r.Start.Character <= pos.Character && pos.Character <= r.End.Character
	}
	for _, r := range []string{nsVars, nsSecrets, nsSteps} {
		for _, decl := range declarations(doc.Text, lines, d, r) {
			if within(decl.rng) || (decl.key != nil && within(*decl.key)) {
				return renameSymbol{root: r, name: decl.name, target: decl.rng}, true
			}
		}
	}
	return renameSymbol{}, false
}

type declaration struct {
	name string
	node *ast.MappingValueNode // the entry of the key, or of the id
	rng  Range
	key  *Range // the "id" key of a step id, which also selects it
}

// declarations returns the declarations of a namespace written in a
// scenario document: the keys of vars or secrets at the top, in steps and in
// bind, or the ids of the steps. A declaration reached through an alias or a
// merge key, or whose id is an alias, is not among them.
func declarations(text string, lines lineIndex, d renameDoc, root string) []declaration {
	var out []declaration
	addKeys := func(node ast.Node) {
		for _, mv := range ownEntries(node) {
			if key, ok := mv.Key.(*ast.StringNode); ok {
				if r, ok := scalarRange(text, lines, key); ok {
					out = append(out, declaration{name: key.Value, node: mv, rng: r})
				}
			}
		}
	}
	direct := func(entries []*ast.MappingValueNode, key string) *ast.MappingValueNode {
		for _, mv := range entries {
			if mv.Key != nil && keyName(mv.Key) == key {
				return mv
			}
		}
		return nil
	}
	value := func(mv *ast.MappingValueNode) ast.Node {
		if mv == nil {
			return nil
		}
		return mv.Value
	}
	body := ownEntries(d.node)
	var steps []ast.Node
	if seq, ok := unwrapAnchor(value(direct(body, nsSteps))).(*ast.SequenceNode); ok {
		steps = seq.Values
	}
	if root == nsSteps {
		for _, step := range steps {
			mv := direct(ownEntries(step), "id")
			if mv == nil {
				continue
			}
			id, ok := mv.Value.(*ast.StringNode)
			if !ok {
				continue
			}
			r, ok := scalarRange(text, lines, id)
			if !ok {
				continue
			}
			decl := declaration{name: id.Value, node: mv, rng: r}
			if key, ok := mv.Key.(*ast.StringNode); ok {
				if kr, ok := scalarRange(text, lines, key); ok {
					decl.key = &kr
				}
			}
			out = append(out, decl)
		}
		return out
	}
	addKeys(value(direct(body, root)))
	for _, step := range steps {
		entries := ownEntries(step)
		addKeys(value(direct(entries, root)))
		addKeys(value(direct(ownEntries(value(direct(entries, "bind"))), root)))
	}
	return out
}

// scalarRange returns the range of the value of a single-line string node,
// without its quotes.
func scalarRange(text string, lines lineIndex, node *ast.StringNode) (Range, bool) {
	tok := node.GetToken()
	if tok == nil {
		return Range{}, false
	}
	m := newValueMap(text, lines, lines.offset(text, tok.Position.Line, tok.Position.Column), node.Value)
	if len(m.offsets) == 0 {
		return Range{}, false
	}
	r := m.runeRange(0, len(m.offsets)-1)
	return r, r.Start.Line == r.End.Line
}

func appendRange(ranges []Range, r Range) []Range {
	if slices.Contains(ranges, r) {
		return ranges
	}
	return append(ranges, r)
}

func compareRanges(a, b Range) int {
	if a.Start.Line != b.Start.Line {
		return a.Start.Line - b.Start.Line
	}
	return a.Start.Character - b.Start.Character
}
