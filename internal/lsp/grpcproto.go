package lsp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"dario.cat/mergo"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/scenarigo/scenarigo/internal/filepathutil"
	"github.com/scenarigo/scenarigo/internal/lsp/yamlutil"
	"github.com/scenarigo/scenarigo/protocol/grpc"
	grpcproto "github.com/scenarigo/scenarigo/protocol/grpc/proto"
)

// gRPC support from proto files.
//
// A gRPC step reads proto files when it has no client, reflection is
// disabled and its options list proto files, the step's options winning over
// the ones of scenarigo.yaml (protocol/grpc/request.go,
// request_proto_client.go). The server applies the same rules, compiles the
// files with scenarigo's compiler, and uses the service descriptors for
// completion, diagnostics and hover. It never uses reflection, which would
// need a connection.
//
// Compiled files are cached by import paths and files. A cached compilation
// is used while every proto file it read is unchanged (same file, size and
// modification time), so that changes outside the workspace folders, which
// no watcher reports, are seen too. A failed compilation only means no proto
// support for the step; it is tried again after a while, since the files
// that broke it are not known.

// protoCompileTimeout bounds one compilation.
const protoCompileTimeout = 5 * time.Second

// Delays before a failed compilation is tried again.
const (
	protoRetryAfterError   = 5 * time.Second
	protoRetryAfterTimeout = time.Minute
)

type protoCacheEntry struct {
	fds     grpcproto.FileDescriptors
	deps    map[string]string // proto path -> protoFileStamp
	retryAt time.Time         // when a failed compilation is tried again
}

// protoLookup finds the compiled proto files of the gRPC steps of one
// request: scenarigo.yaml is read once, each cached compilation is checked
// once, and the options of all the steps share one budget of resolved
// values.
type protoLookup struct {
	s        *Server
	config   func() *grpc.Option
	compiled map[string]grpcproto.FileDescriptors
	budget   int
}

func (s *Server) newProtoLookup() *protoLookup {
	return &protoLookup{
		s:        s,
		config:   sync.OnceValue(s.grpcConfigOptions),
		compiled: map[string]grpcproto.FileDescriptors{},
		budget:   maxResolvedValues,
	}
}

// step returns the compiled proto files of a gRPC step, or nil when the
// step does not use proto files or they cannot be compiled.
func (l *protoLookup) step(doc *document, v *yamlView, step ast.Node) grpcproto.FileDescriptors {
	entries := v.entries(step)
	// scenarigo looks protocols up by their lower-case name.
	if !strings.EqualFold(v.stringValue(v.entryValue(entries, "protocol")), "grpc") {
		return nil
	}
	request := v.entries(v.entryValue(entries, "request"))
	if hasClient(v, v.entryValue(request, "client")) {
		return nil
	}
	opts := &grpc.RequestOptions{}
	if node := v.entryValue(request, "options"); node != nil {
		var stepOpts grpc.RequestOptions
		if err := decodeResolved(v, node, &stepOpts, &l.budget); err != nil {
			return nil
		}
		if err := mergo.Merge(opts, &stepOpts); err != nil {
			return nil
		}
	}
	if cfg := l.config(); cfg != nil && cfg.Request != nil {
		if err := mergo.Merge(opts, cfg.Request, mergo.WithoutDereference); err != nil {
			return nil
		}
	}
	if opts.Reflection.IsEnabled() || opts.Proto == nil || len(opts.Proto.Files) == 0 {
		return nil
	}
	// Paths are relative to the scenario, even those of scenarigo.yaml.
	dir := filepath.Dir(uriToPath(doc.URI))
	imports := make([]string, 0, len(opts.Proto.Imports))
	files := make([]string, 0, len(opts.Proto.Files))
	for _, p := range opts.Proto.Imports {
		imports = append(imports, filepathutil.From(dir, p))
	}
	for _, p := range opts.Proto.Files {
		if len(imports) == 0 {
			p = filepathutil.From(dir, p)
		}
		files = append(files, p)
	}
	for _, p := range slices.Concat(imports, files) {
		if strings.Contains(p, "{{") {
			return nil // evaluated at run time
		}
	}
	if len(imports) == 0 {
		imports, files = rootRelative(folderPath(l.s.rootURI), files)
	}
	key := protoCacheKey(imports, files)
	fds, ok := l.compiled[key]
	if !ok {
		fds = l.s.compileProtos(imports, files)
		l.compiled[key] = fds
	}
	return fds
}

// rootRelative makes the files of a compilation without import paths
// relative to the workspace root, which becomes the import path. scenarigo
// reads such files by their absolute paths, and the files they import from
// the current directory, which is where scenarigo.yaml is when it runs; the
// server's own directory means nothing. Without a root, or for a file that
// cannot be made relative to it, the files are left as they are.
func rootRelative(root string, files []string) ([]string, []string) {
	if root == "" {
		return nil, files
	}
	rel := make([]string, 0, len(files))
	for _, f := range files {
		r, err := filepath.Rel(root, f)
		if err != nil {
			return nil, files
		}
		rel = append(rel, r)
	}
	return []string{root}, rel
}

// maxResolvedValues bounds the option values, with the entries that merge
// keys bring, that the steps of one request resolve, and apart from them
// those of scenarigo.yaml: a few lines of nested aliases would otherwise
// expand to millions of values on every keystroke, and many steps can share
// one alias.
const maxResolvedValues = 100_000

var errTooManyValues = errors.New("the aliases expand to too many values")

// decodeResolved decodes a YAML node into out as the loader reads it:
// aliases resolve as the view resolves them, and merge keys, tags and block
// scalars read as at run time. yaml.NodeToValue alone does not resolve
// aliases whose anchor is outside the node. The values it resolves are taken
// from budget.
func decodeResolved(v *yamlView, node ast.Node, out any, budget *int) error {
	r := &resolver{view: v, budget: budget}
	value, err := r.value(node)
	if err != nil {
		return err
	}
	if value == nil {
		return nil // null options are no options, as at run time
	}
	return remarshal(value, out)
}

type resolver struct {
	view   *yamlView
	budget *int
}

// value returns the plain value of a node; of a key and a merge key that
// brings it, the one written last wins, as in yamlView.entryValue.
func (r *resolver) value(node ast.Node) (any, error) {
	if *r.budget--; *r.budget < 0 {
		return nil, errTooManyValues
	}
	node, tag := r.peel(node)
	switch n := node.(type) {
	case *ast.MappingNode, *ast.MappingValueNode:
		m := map[string]any{}
		entries := r.view.entries(n)
		// Merged entries cost too, even when their keys repeat.
		if *r.budget -= len(entries); *r.budget < 0 {
			return nil, errTooManyValues
		}
		for _, mv := range entries {
			k := keyString(r.view, mv.Key)
			if _, ok := m[k]; ok {
				continue
			}
			value, err := r.value(mv.Value)
			if err != nil {
				return nil, err
			}
			m[k] = value
		}
		return m, nil
	case *ast.SequenceNode:
		items := make([]any, 0, len(n.Values))
		for _, item := range n.Values {
			value, err := r.value(item)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		return items, nil
	case *ast.LiteralNode:
		if n.Value == nil {
			return tagged(tag, ""), nil
		}
		return tagged(tag, n.Value.Value), nil
	case ast.ScalarNode:
		return tagged(tag, n.GetValue()), nil
	default:
		return nil, nil //nolint:nilnil // null, or nothing to decode
	}
}

// peel returns the node behind anchors, aliases and tags, and the tag.
func (r *resolver) peel(node ast.Node) (ast.Node, string) {
	tag := ""
	for range maxAliasDepth {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value
		case *ast.AliasNode:
			if n.Value == nil || n.Value.GetToken() == nil {
				return nil, ""
			}
			node = r.view.anchors[n.Value.GetToken().Value]
		case *ast.TagNode:
			if n.Start != nil {
				tag = n.Start.Value
			}
			node = n.Value
		default:
			return node, tag
		}
	}
	return nil, ""
}

// tagged applies a standard tag to a scalar, as a YAML decoder does.
func tagged(tag string, value any) any {
	s := ""
	if value != nil {
		s = fmt.Sprint(value)
	}
	switch tag {
	case "!!str":
		return s
	case "!!bool":
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	case "!!int":
		if i, err := strconv.ParseInt(s, 0, 64); err == nil {
			return i
		}
	case "!!float":
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	case "!!null":
		return nil
	}
	return value
}

// keyString returns a mapping key as the loader reads it, without quotes.
func keyString(v *yamlView, key ast.MapKeyNode) string {
	if s, ok := v.unwrap(key).(ast.ScalarNode); ok {
		return fmt.Sprint(s.GetValue())
	}
	if key == nil {
		return ""
	}
	return key.String()
}

// remarshal converts a decoded value into a struct through YAML.
func remarshal(value, out any) error {
	b, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(b, out)
}

// hasClient reports whether a step sets request.client, which it then calls
// instead of a client built from the proto files.
func hasClient(v *yamlView, node ast.Node) bool {
	switch n := v.unwrap(node).(type) {
	case nil, *ast.NullNode:
		return false
	case *ast.StringNode:
		return n.Value != ""
	default:
		return true
	}
}

// grpcConfigOptions returns the gRPC options of scenarigo.yaml.
func (s *Server) grpcConfigOptions() *grpc.Option {
	text, _, ok := s.readConfigText()
	if !ok {
		return nil
	}
	parsed := yamlutil.Parse(text)
	if parsed == nil || parsed.File == nil || len(parsed.File.Docs) == 0 {
		return nil
	}
	// scenarigo looks the protocols of scenarigo.yaml up by their lower-case
	// name too.
	v := documentView(parsed.File, 0)
	var node ast.Node
	for _, mv := range v.entries(v.entryValue(v.entries(parsed.File.Docs[0].Body), "protocols")) {
		if k := keyString(v, mv.Key); k == "grpc" || node == nil && strings.EqualFold(k, "grpc") {
			node = mv.Value
		}
	}
	if node == nil {
		return nil
	}
	var opt grpc.Option
	budget := maxResolvedValues
	if err := decodeResolved(v, node, &opt, &budget); err != nil {
		return nil
	}
	return &opt
}

// compileProtos compiles proto files, or returns the cached result.
func (s *Server) compileProtos(imports, files []string) grpcproto.FileDescriptors {
	key := protoCacheKey(imports, files)
	s.protoMu.Lock()
	defer s.protoMu.Unlock()
	now := time.Now()
	if e, ok := s.protoCache[key]; ok && e.fresh(imports, now) {
		return e.fds
	}
	ctx, cancel := context.WithTimeout(context.Background(), protoCompileTimeout)
	defer cancel()
	entry := &protoCacheEntry{}
	fds, err := grpcproto.NewCompiler(imports, grpcproto.WithSourceInfo()).Compile(ctx, files)
	if err != nil {
		s.logger.Printf("compile proto files %v: %v", files, err)
		entry.deps = map[string]string{}
		for _, f := range files {
			entry.deps[f] = protoFileStamp(imports, f)
		}
		// From the end of the compilation, which can take seconds.
		entry.retryAt = time.Now().Add(protoRetryDelay(err))
	} else {
		entry.fds = fds
		entry.deps = protoDeps(imports, fds)
	}
	if s.protoCache == nil {
		s.protoCache = map[string]*protoCacheEntry{}
	}
	s.protoCache[key] = entry
	return entry.fds
}

// protoRetryDelay returns how long a failed compilation stays cached. A
// compilation that ran out of time is not tried again soon, since it blocks
// the server while it runs.
func protoRetryDelay(err error) time.Duration {
	if errors.Is(err, context.DeadlineExceeded) {
		return protoRetryAfterTimeout
	}
	return protoRetryAfterError
}

// fresh reports whether a cached compilation can still be used.
func (e *protoCacheEntry) fresh(imports []string, now time.Time) bool {
	if !e.retryAt.IsZero() && !now.Before(e.retryAt) {
		return false
	}
	for path, stamp := range e.deps {
		if protoFileStamp(imports, path) != stamp {
			return false
		}
	}
	return true
}

// protoCacheKey identifies a compilation by its import paths and files.
func protoCacheKey(imports, files []string) string {
	return strings.Join(imports, "\x00") + "\x01" + strings.Join(files, "\x00")
}

// protoDeps returns the stamps of the proto files a compilation read: the
// compiled files and the files they import, directly or not.
func protoDeps(imports []string, fds grpcproto.FileDescriptors) map[string]string {
	deps := map[string]string{}
	var visit func(fd protoreflect.FileDescriptor)
	visit = func(fd protoreflect.FileDescriptor) {
		if _, ok := deps[fd.Path()]; ok {
			return
		}
		deps[fd.Path()] = protoFileStamp(imports, fd.Path())
		imported := fd.Imports()
		for i := range imported.Len() {
			visit(imported.Get(i).FileDescriptor)
		}
	}
	for _, f := range fds {
		visit(f)
	}
	return deps
}

// protoFileStamp identifies the file a proto path resolves to, as the
// compiler resolves it (the first import path that has it), with its size
// and modification time. A path that resolves to no file, such as a
// standard import, has an empty stamp.
func protoFileStamp(imports []string, path string) string {
	candidates := []string{path}
	if len(imports) > 0 {
		candidates = make([]string, 0, len(imports))
		for _, imp := range imports {
			candidates = append(candidates, filepath.Join(imp, path))
		}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil {
			return fmt.Sprintf("%s@%d@%s", c, info.Size(), info.ModTime())
		}
	}
	return ""
}

// forgetProtos drops the compiled proto files, after a proto file changed.
func (s *Server) forgetProtos() {
	s.protoMu.Lock()
	defer s.protoMu.Unlock()
	s.protoCache = nil
}

// stepAtLine returns the step of the scenario document at a line that
// contains it, and the view that reads the document.
func stepAtLine(doc *document, line int) (ast.Node, *yamlView) {
	if doc.Parsed == nil || doc.Parsed.File == nil {
		return nil, nil
	}
	i := docIndexAt(docStartLines(doc.Parsed.File), line)
	v := documentView(doc.Parsed.File, i)
	body := v.entries(doc.Parsed.File.Docs[i].Body)
	var found ast.Node
	for _, step := range v.sequence(v.entryValue(body, nsSteps)) {
		if first, _ := nodeLines(step); first >= 0 && first <= line {
			found = step
		}
	}
	return found, v
}

// protoMethod returns the method a step calls, or nil.
func protoMethod(fds grpcproto.FileDescriptors, v *yamlView, step ast.Node) protoreflect.MethodDescriptor {
	request := v.entries(v.entryValue(v.entries(step), "request"))
	sd, err := fds.ResolveService(protoreflect.FullName(v.stringValue(v.entryValue(request, "service"))))
	if err != nil {
		return nil
	}
	return sd.Methods().ByName(protoreflect.Name(v.stringValue(v.entryValue(request, "method"))))
}

// messageOf returns the message of a step that a path below the step
// starts in: the input of the method under request.message(s), the output
// under expect.message(s). It also returns the rest of the path.
func messageOf(md protoreflect.MethodDescriptor, path []string) (protoreflect.MessageDescriptor, []string) {
	if md == nil || len(path) < 2 {
		return nil, nil
	}
	var msg protoreflect.MessageDescriptor
	switch path[0] {
	case "request":
		msg = md.Input()
	case "expect":
		msg = md.Output()
	default:
		return nil, nil
	}
	switch path[1] {
	case "message":
		return msg, path[2:]
	case "messages":
		rest := path[2:]
		if len(rest) > 0 && isNumeric(rest[0]) {
			rest = rest[1:]
		}
		return msg, rest
	}
	return nil, nil
}

// isNumeric reports whether s is a sequence index.
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// findField finds a field by the names scenarigo accepts: the proto name,
// the text name and the JSON name.
func findField(md protoreflect.MessageDescriptor, name string) protoreflect.FieldDescriptor {
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if string(f.Name()) == name || f.TextName() == name || f.JSONName() == name {
			return f
		}
	}
	return nil
}

// ownJSONForms are the messages that protojson reads in a form of their
// own instead of an object of their fields: a Timestamp is a string, a
// Struct any object, a wrapper its value. Other well-known messages, such
// as google.protobuf.Empty, are objects of their fields.
var ownJSONForms = map[protoreflect.FullName]bool{
	"google.protobuf.Any":         true,
	"google.protobuf.Timestamp":   true,
	"google.protobuf.Duration":    true,
	"google.protobuf.Struct":      true,
	"google.protobuf.Value":       true,
	"google.protobuf.ListValue":   true,
	"google.protobuf.FieldMask":   true,
	"google.protobuf.BoolValue":   true,
	"google.protobuf.BytesValue":  true,
	"google.protobuf.DoubleValue": true,
	"google.protobuf.FloatValue":  true,
	"google.protobuf.Int32Value":  true,
	"google.protobuf.Int64Value":  true,
	"google.protobuf.StringValue": true,
	"google.protobuf.UInt32Value": true,
	"google.protobuf.UInt64Value": true,
}

// ownJSONForm reports whether a message has a JSON form of its own.
func ownJSONForm(md protoreflect.MessageDescriptor) bool {
	return ownJSONForms[md.FullName()]
}

// resolveMessage follows a path of field names, indexes and map keys from a
// message, and returns the message the path ends in, or nil.
func resolveMessage(md protoreflect.MessageDescriptor, path []string) protoreflect.MessageDescriptor {
	for i := 0; i < len(path); i++ {
		if md == nil || ownJSONForm(md) {
			return nil
		}
		f := findField(md, path[i])
		if f == nil {
			return nil
		}
		switch {
		case f.IsMap():
			if i+1 >= len(path) {
				return nil // a map key is being typed
			}
			i++ // the map key
			md = f.MapValue().Message()
		case f.IsList():
			if i+1 < len(path) && isNumeric(path[i+1]) {
				i++
			}
			md = f.Message()
		default:
			md = f.Message()
		}
	}
	if md != nil && ownJSONForm(md) {
		return nil
	}
	return md
}

// fieldType describes the type of a field.
func fieldType(f protoreflect.FieldDescriptor) string {
	kind := func(f protoreflect.FieldDescriptor) string {
		switch {
		case f.Message() != nil:
			return string(f.Message().FullName())
		case f.Enum() != nil:
			return string(f.Enum().FullName())
		default:
			return f.Kind().String()
		}
	}
	switch {
	case f.IsMap():
		return fmt.Sprintf("map<%s, %s>", kind(f.MapKey()), kind(f.MapValue()))
	case f.IsList():
		return "repeated " + kind(f)
	default:
		return kind(f)
	}
}

// comments returns the leading comments of a descriptor, when the source
// information was kept.
func comments(d protoreflect.Descriptor) string {
	return strings.TrimSpace(d.ParentFile().SourceLocations().ByDescriptor(d).LeadingComments)
}

// completeProto completes service and method names and message fields of a
// gRPC step that uses proto files. It reports false when it does not apply,
// so that the schema completion runs.
func (s *Server) completeProto(doc *document, ctx *yamlutil.CursorContext, pos Position) ([]CompletionItem, bool) {
	if doc.Parsed == nil || len(ctx.Path) < 3 || ctx.Path[0] != nsSteps {
		return nil, false
	}
	path := ctx.Path[1:]
	step, v := stepAtLine(doc, pos.Line)
	if step == nil {
		return nil, false
	}
	fds := s.newProtoLookup().step(doc, v, step)
	if fds == nil {
		return nil, false
	}
	var items []CompletionItem
	switch {
	case ctx.Type == yamlutil.CursorContextValue && slices.Equal(path, []string{"request", "service"}):
		slot, ok := valueSlotAt(doc.Text, pos)
		if !ok {
			return nil, false
		}
		names, _ := fds.ListServices()
		for _, n := range names {
			item := slot.item(string(n))
			item.Kind, item.Detail = CompletionItemKindModule, "gRPC service"
			if sd, err := fds.ResolveService(n); err == nil {
				item.Documentation = comments(sd)
			}
			items = append(items, item)
		}
	case ctx.Type == yamlutil.CursorContextValue && slices.Equal(path, []string{"request", "method"}):
		request := v.entries(v.entryValue(v.entries(step), "request"))
		sd, err := fds.ResolveService(protoreflect.FullName(v.stringValue(v.entryValue(request, "service"))))
		if err != nil {
			return nil, false
		}
		slot, ok := valueSlotAt(doc.Text, pos)
		if !ok {
			return nil, false
		}
		methods := sd.Methods()
		for i := range methods.Len() {
			m := methods.Get(i)
			item := slot.item(string(m.Name()))
			item.Kind = CompletionItemKindFunction
			item.Detail = fmt.Sprintf("(%s) returns (%s)", m.Input().FullName(), m.Output().FullName())
			item.Documentation = comments(m)
			items = append(items, item)
		}
	case ctx.Type == yamlutil.CursorContextKey:
		msg, rest := messageOf(protoMethod(fds, v, step), path)
		md := resolveMessage(msg, rest)
		if md == nil {
			return nil, false
		}
		items = completeFields(md, doc.Text, pos, path[0] == "request")
	default:
		return nil, false
	}
	return items, len(items) > 0
}

// completeFields completes the keys of a message: the fields not set yet,
// by any of their names, and for a request message not in a oneof that is
// set already, since protojson rejects both. The keys already set are read
// from the text around the cursor, which is current while the parsed
// document may lag behind a line being typed. A key is completed with its
// JSON name, or with its proto name when that is what the typed prefix
// matches.
func completeFields(md protoreflect.MessageDescriptor, text string, pos Position, request bool) []CompletionItem {
	key := keyAt(text, pos)
	if key.quoted {
		return nil
	}
	set := map[protoreflect.FieldNumber]bool{}
	oneofs := map[protoreflect.FullName]bool{}
	for _, k := range siblingKeys(strings.Split(text, "\n"), pos.Line, key) {
		if f := findField(md, k); f != nil {
			set[f.Number()] = true
			if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() {
				oneofs[o.FullName()] = true
			}
		}
	}
	var items []CompletionItem
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if set[f.Number()] {
			continue
		}
		if o := f.ContainingOneof(); request && o != nil && !o.IsSynthetic() && oneofs[o.FullName()] {
			continue
		}
		name := f.JSONName()
		switch {
		case strings.HasPrefix(name, key.prefix):
		case strings.HasPrefix(string(f.Name()), key.prefix):
			name = string(f.Name())
		default:
			continue
		}
		insert := name
		switch {
		case key.colon:
		case f.Message() != nil || f.IsList() || f.IsMap():
			insert += ":"
		default:
			insert += ": "
		}
		items = append(items, CompletionItem{
			Label:         name,
			Kind:          CompletionItemKindField,
			Detail:        fieldType(f),
			Documentation: comments(f),
			InsertText:    insert,
			TextEdit:      &TextEdit{Range: key.rng, NewText: insert},
			SortText:      fmt.Sprintf("%03d_%s", i, name),
		})
	}
	return items
}

// keySlot is the key under the cursor: the range of the word, the part of
// it before the cursor, whether a colon follows it, and whether a sequence
// dash comes before it on its line.
type keySlot struct {
	rng    Range
	prefix string
	colon  bool
	dash   bool
	quoted bool
}

func isKeyByte(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func keyAt(text string, pos Position) keySlot {
	line := lineAt(text, pos.Line)
	cursor := min(pos.Character, len(line))
	start, end := cursor, cursor
	for start > 0 && isKeyByte(line[start-1]) {
		start--
	}
	for end < len(line) && isKeyByte(line[end]) {
		end++
	}
	return keySlot{
		rng:    Range{Start: Position{Line: pos.Line, Character: start}, End: Position{Line: pos.Line, Character: end}},
		prefix: line[start:cursor],
		colon:  strings.HasPrefix(strings.TrimLeft(line[end:], " \t"), ":"),
		dash:   strings.HasSuffix(strings.TrimRight(line[:start], " "), "-"),
		quoted: start > 0 && (line[start-1] == '"' || line[start-1] == '\''),
	}
}

// siblingKeys returns the keys of the block mapping that the key at a line
// belongs to, above and below it: the keys at the same column, up to a line
// indented less. A sequence item ends the mapping, and the first key of an
// item sits after its dash.
func siblingKeys(lines []string, line int, key keySlot) []string {
	if line < 0 || line >= len(lines) {
		return nil
	}
	column := key.rng.Start.Character
	var keys []string
	// visit reports whether the scan goes on past the line.
	visit := func(l string) bool {
		l = strings.TrimRight(l, "\r")
		content := strings.TrimLeft(l, " ")
		indent := len(l) - len(content)
		switch {
		case strings.TrimSpace(content) == "" || strings.HasPrefix(content, "#"):
			return true
		case indent > column:
			return true
		case indent == column:
			if !strings.HasPrefix(content, "- ") && content != "-" {
				keys = append(keys, mappingKey(content))
			}
			return true
		}
		// A line indented less ends the mapping; when it is the dash of the
		// item the mapping belongs to, its first key counts.
		col := indent
		for strings.HasPrefix(l[col:], "- ") {
			col += 2
			for col < len(l) && l[col] == ' ' {
				col++
			}
		}
		if col == column && col > indent {
			keys = append(keys, mappingKey(l[col:]))
		}
		return false
	}
	if !key.dash {
		for i := line - 1; i >= 0 && visit(lines[i]); i-- {
		}
	}
	for i := line + 1; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], "\r")
		content := strings.TrimLeft(l, " ")
		if indent := len(l) - len(content); indent < column && strings.TrimSpace(content) != "" && !strings.HasPrefix(content, "#") {
			break // the next item or the parent's next key
		}
		if !visit(lines[i]) {
			break
		}
	}
	return keys
}

// mappingKey returns the key of a "key: value" line, without quotes, or "".
func mappingKey(content string) string {
	k, _, ok := strings.Cut(content, ":")
	if !ok {
		return ""
	}
	return strings.Trim(strings.TrimSpace(k), `"'`)
}

// valueSlot is where a completed value goes: a range over the value of the
// key on the cursor's line and the cursor, the blanks to keep before the
// value, the quote of a quoted value, and a blank to add before a comment
// that follows the range.
type valueSlot struct {
	rng   Range
	lead  string
	quote string
	trail string
}

func skipBlanks(line string, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

// valueSlotAt finds the value of the key on the cursor's line. Items replace
// all of it, quotes kept, so that a dotted name is not doubled: clients take
// only the word before the cursor otherwise. An anchor or a tag before the
// value stays. It reports false when the cursor is in a comment or before
// an anchor or a tag.
func valueSlotAt(text string, pos Position) (valueSlot, bool) {
	line := strings.TrimRight(lineAt(text, pos.Line), "\r")
	cursor := min(pos.Character, len(line))
	colon := strings.Index(line[:cursor], ":")
	if colon < 0 {
		return valueSlot{}, false
	}
	vs := skipBlanks(line, colon+1)
	for vs < len(line) && (line[vs] == '&' || line[vs] == '!') {
		end := strings.IndexAny(line[vs:], " \t")
		if end < 0 || cursor < vs+end {
			return valueSlot{}, false // the anchor or tag itself
		}
		vs = skipBlanks(line, vs+end)
	}
	if cursor < vs && strings.TrimSpace(line[cursor:vs]) != "" {
		return valueSlot{}, false
	}
	slot := valueSlot{lead: line[min(vs, cursor):vs]}
	if vs == colon+1 {
		slot.lead = " " // "key:value" is not a mapping
	}
	ve, comment := scalarEnd(line, vs)
	if vs < len(line) && (line[vs] == '"' || line[vs] == '\'') {
		slot.quote = line[vs : vs+1]
	}
	if comment >= 0 && cursor > comment {
		return valueSlot{}, false
	}
	slot.rng = Range{
		Start: Position{Line: pos.Line, Character: min(vs, cursor)},
		End:   Position{Line: pos.Line, Character: max(ve, cursor)},
	}
	if end := slot.rng.End.Character; end < len(line) && line[end] == '#' {
		slot.trail = " " // a # right after the value would join it
	}
	return slot, true
}

// scalarEnd returns where the scalar that starts at vs on a line ends, after
// the closing quote of a quoted scalar (with its escapes: a doubled single
// quote in single quotes, a backslash in double quotes), and where a comment after it
// starts, or -1. A # starts a comment after a blank, or where the value
// would start.
func scalarEnd(line string, vs int) (int, int) {
	commentFrom := func(i int) int {
		for ; i < len(line); i++ {
			if line[i] == '#' && (line[i-1] == ' ' || line[i-1] == '\t') {
				return i
			}
		}
		return -1
	}
	if vs >= len(line) {
		return vs, -1
	}
	switch q := line[vs]; q {
	case '\'', '"':
		for i := vs + 1; i < len(line); i++ {
			switch {
			case q == '"' && line[i] == '\\':
				i++
			case line[i] == q && q == '\'' && i+1 < len(line) && line[i+1] == '\'':
				i++
			case line[i] == q:
				return i + 1, commentFrom(i + 1)
			}
		}
		return len(strings.TrimRight(line, " \t")), -1 // not closed yet
	case '#':
		return vs, vs
	}
	comment := commentFrom(vs + 1)
	end := len(line)
	if comment >= 0 {
		end = comment
	}
	return vs + len(strings.TrimRight(line[vs:end], " \t")), comment
}

// item returns a completion item that puts a name in the slot.
func (s valueSlot) item(name string) CompletionItem {
	return CompletionItem{
		Label:      name,
		FilterText: s.quote + name,
		TextEdit:   &TextEdit{Range: s.rng, NewText: s.lead + s.quote + name + s.quote + s.trail},
	}
}

// hoverProto describes the service, the method or the message field under
// the cursor.
func (s *Server) hoverProto(doc *document, nodePath *yamlutil.NodePath, pos Position) *Hover {
	keys := nodePath.Keys
	if doc.Parsed == nil || len(keys) < 4 || keys[0] != nsSteps || !isNumeric(keys[1]) {
		return nil
	}
	i := docIndexAt(docStartLines(doc.Parsed.File), pos.Line)
	v := documentView(doc.Parsed.File, i)
	steps := v.sequence(v.entryValue(v.entries(doc.Parsed.File.Docs[i].Body), nsSteps))
	idx := 0
	if _, err := fmt.Sscanf(keys[1], "%d", &idx); err != nil || idx >= len(steps) {
		return nil
	}
	fds := s.newProtoLookup().step(doc, v, steps[idx])
	if fds == nil {
		return nil
	}
	path := keys[2:]
	var content string
	switch {
	case slices.Equal(path, []string{"request", "service"}):
		sd, err := fds.ResolveService(protoreflect.FullName(v.stringValue(v.entryValue(v.entries(v.entryValue(v.entries(steps[idx]), "request")), "service"))))
		if err != nil {
			return nil
		}
		content = fmt.Sprintf("**service** `%s`\n\n%s", sd.FullName(), comments(sd))
	case slices.Equal(path, []string{"request", "method"}):
		md := protoMethod(fds, v, steps[idx])
		if md == nil {
			return nil
		}
		content = fmt.Sprintf("**rpc** `%s(%s) returns (%s)`\n\n%s", md.Name(), md.Input().FullName(), md.Output().FullName(), comments(md))
	default:
		msg, rest := messageOf(protoMethod(fds, v, steps[idx]), path)
		if msg == nil || len(rest) == 0 {
			return nil
		}
		md := resolveMessage(msg, rest[:len(rest)-1])
		if md == nil {
			return nil
		}
		f := findField(md, rest[len(rest)-1])
		if f == nil {
			return nil
		}
		content = fmt.Sprintf("**%s** (JSON `%s`) `%s`\n\nField of `%s`\n\n%s", f.Name(), f.JSONName(), fieldType(f), md.FullName(), comments(f))
	}
	return &Hover{Contents: MarkupContent{Kind: "markdown", Value: strings.TrimSpace(content)}}
}

// protoDiagnostics reports unknown services, methods and message fields of
// the gRPC steps that use proto files. A ytt template is not checked: its
// branches can each set a field, and an annotation can fill in a value.
func (s *Server) protoDiagnostics(doc *document) []Diagnostic {
	if doc.Parsed == nil || doc.Parsed.File == nil || doc.Parsed.Text != doc.Text || strings.Contains(doc.Text, "#@") {
		return nil
	}
	c := &protoChecker{text: doc.Text, lines: newLineIndex(doc.Text), checked: map[checkedNode]bool{}, budget: maxCheckedEntries, nameBudget: maxCheckedNameBytes, warned: map[warning]bool{}, templated: map[ast.MapKeyNode]bool{}, located: map[*ast.StringNode]located{}}
	lookup := s.newProtoLookup()
	for v, d := range yamlDocuments(doc.Parsed.File) {
		c.view = v
		for _, step := range v.sequence(v.entryValue(v.entries(d.Body), nsSteps)) {
			if fds := lookup.step(doc, v, step); fds != nil {
				c.checkStep(fds, step)
			}
		}
	}
	return c.diags
}

type protoChecker struct {
	text  string
	lines lineIndex
	view  *yamlView
	diags []Diagnostic
	// checked holds the nodes already checked as a message, or as the list
	// or map of a message field: what an alias brings is checked once, so a
	// message that holds itself ends.
	checked map[checkedNode]bool
	// budget is what is left of maxCheckedEntries, and nameBudget of
	// maxCheckedNameBytes.
	budget     int
	nameBudget int
	warned     map[warning]bool
	// A key or a name that aliases bring into many messages is read in full
	// once: whether it holds a template, and where it is.
	templated map[ast.MapKeyNode]bool
	located   map[*ast.StringNode]located
}

type located struct {
	r  Range
	ok bool
}

// maxCheckedEntries and maxCheckedNameBytes bound the message entries, and
// the bytes of the key, service and method names, that the checks of one
// file look up: aliases and merge keys can bring one mapping, or one long
// name, into many messages and steps. What lies past either is not checked.
const (
	maxCheckedEntries   = 100_000
	maxCheckedNameBytes = 1 << 20
)

// readName takes a name the checks are about to look up from the name
// budget, and reports whether it fits.
func (c *protoChecker) readName(name string) bool {
	c.nameBudget -= len(name)
	return c.nameBudget >= 0
}

type checkedNode struct {
	md      protoreflect.MessageDescriptor
	node    ast.Node
	request bool
	kind    checkedKind
}

type checkedKind int

const (
	checkedMessageKind checkedKind = iota
	checkedListKind
	checkedMapKind
)

type warning struct {
	r   Range
	msg string
}

func (c *protoChecker) checkStep(fds grpcproto.FileDescriptors, step ast.Node) {
	v := c.view
	entries := v.entries(step)
	request := v.entries(v.entryValue(entries, "request"))
	service, ok := v.unwrap(v.entryValue(request, "service")).(*ast.StringNode)
	if !ok || !c.readName(service.Value) || strings.Contains(service.Value, "{{") {
		return
	}
	sd, err := fds.ResolveService(protoreflect.FullName(service.Value))
	if err != nil {
		c.warn(service, fmt.Sprintf("unknown gRPC service %q in the proto files", service.Value))
		return
	}
	method, ok := v.unwrap(v.entryValue(request, "method")).(*ast.StringNode)
	if !ok || !c.readName(method.Value) || strings.Contains(method.Value, "{{") {
		return
	}
	md := sd.Methods().ByName(protoreflect.Name(method.Value))
	if md == nil {
		c.warn(method, fmt.Sprintf("unknown method %q of %s", method.Value, sd.FullName()))
		return
	}
	expect := v.entries(v.entryValue(entries, "expect"))
	c.checkMessage(md.Input(), v.entryValue(request, "message"), true)
	c.checkMessage(md.Output(), v.entryValue(expect, "message"), false)
	c.checkList(md.Input(), v.entryValue(request, "messages"), true)
	c.checkList(md.Output(), v.entryValue(expect, "messages"), false)
}

// checkMessage checks the keys of a mapping that holds a message. A mapping
// with a template key (an assertion such as {{assert.and <-}}) and a
// template value are not checked. A request message is decoded by
// protojson, which also rejects a field set twice (by two of its names) and
// two members of a oneof; an expected message is a set of assertions, which
// may do both.
func (c *protoChecker) checkMessage(md protoreflect.MessageDescriptor, node ast.Node, request bool) {
	if md == nil || ownJSONForm(md) || !c.first(md, node, request, checkedMessageKind) {
		return
	}
	entries := c.view.entries(node)
	if c.budget -= len(entries); c.budget < 0 {
		return
	}
	for _, mv := range entries {
		if mv.Key != nil && c.isTemplated(mv.Key) {
			return
		}
	}
	setBy := map[protoreflect.FieldNumber]string{}
	oneofs := map[protoreflect.FullName]string{}
	// Of a key and a merge key that brings it, the one written last counts,
	// which entries puts first; the keys are then checked in the order
	// written, so that the second setting of a field is reported.
	seen := map[string]bool{}
	var keys []*ast.MappingValueNode
	for _, mv := range entries {
		key, ok := mv.Key.(*ast.StringNode)
		if !ok {
			continue
		}
		if !c.readName(key.Value) {
			return
		}
		if seen[key.Value] {
			continue // overridden by the same key written later
		}
		seen[key.Value] = true
		keys = append(keys, mv)
	}
	for _, mv := range slices.Backward(keys) {
		key, _ := mv.Key.(*ast.StringNode)
		f := findField(md, key.Value)
		if f == nil {
			c.warn(key, fmt.Sprintf("unknown field %q in %s", key.Value, md.FullName()))
			continue
		}
		if request {
			c.checkSetOnce(f, key, mv.Value, setBy, oneofs)
		}
		c.checkFieldValue(f, mv.Value, request)
	}
}

// checkSetOnce reports a field of a request message set a second time, and
// a second member of a oneof set to a value. protojson ignores a null
// member of a oneof, unless null is a value of the field, and a template may
// give null.
func (c *protoChecker) checkSetOnce(f protoreflect.FieldDescriptor, key *ast.StringNode, value ast.Node, setBy map[protoreflect.FieldNumber]string, oneofs map[protoreflect.FullName]string) {
	if prev, ok := setBy[f.Number()]; ok {
		c.warn(key, fmt.Sprintf("field %s is set twice: %q and %q", f.FullName(), prev, key.Value))
		return
	}
	setBy[f.Number()] = key.Value
	o := f.ContainingOneof()
	if o == nil || o.IsSynthetic() {
		return
	}
	switch n := c.view.unwrap(value).(type) {
	case nil, *ast.NullNode:
		if !nullIsValue(f) {
			return
		}
	case *ast.StringNode:
		if strings.Contains(n.Value, "{{") {
			return
		}
	}
	if prev, ok := oneofs[o.FullName()]; ok {
		c.warn(key, fmt.Sprintf("oneof %s is set twice: %q and %q", o.FullName(), prev, key.Value))
		return
	}
	oneofs[o.FullName()] = key.Value
}

// nullIsValue reports whether protojson reads null as a value of a field
// rather than as no value: google.protobuf.Value and NullValue fields.
func nullIsValue(f protoreflect.FieldDescriptor) bool {
	if m := f.Message(); m != nil {
		return m.FullName() == "google.protobuf.Value"
	}
	if e := f.Enum(); e != nil {
		return e.FullName() == "google.protobuf.NullValue"
	}
	return false
}

func (c *protoChecker) checkFieldValue(f protoreflect.FieldDescriptor, node ast.Node, request bool) {
	switch {
	case f.IsMap():
		if vmd := f.MapValue().Message(); vmd != nil && c.first(vmd, node, request, checkedMapKind) {
			entries := c.view.entries(node)
			if c.budget -= len(entries); c.budget < 0 {
				return
			}
			for _, mv := range entries {
				c.checkMessage(vmd, mv.Value, request)
			}
		}
	case f.Message() == nil:
	case f.IsList():
		c.checkList(f.Message(), node, request)
	default:
		c.checkMessage(f.Message(), node, request)
	}
}

// isTemplated reports whether a mapping key holds a template.
func (c *protoChecker) isTemplated(key ast.MapKeyNode) bool {
	t, ok := c.templated[key]
	if !ok {
		t = strings.Contains(key.String(), "{{")
		c.templated[key] = t
	}
	return t
}

// checkList checks the items of a sequence as messages, once for each
// descriptor and sequence node, within the budget.
func (c *protoChecker) checkList(md protoreflect.MessageDescriptor, node ast.Node, request bool) {
	if md == nil || !c.first(md, node, request, checkedListKind) {
		return
	}
	items := c.view.sequence(node)
	if c.budget -= len(items); c.budget < 0 {
		return
	}
	for _, item := range items {
		c.checkMessage(md, item, request)
	}
}

// first reports whether the node is checked as kind of md for the first
// time, while the budget lasts, and records it.
func (c *protoChecker) first(md protoreflect.MessageDescriptor, node ast.Node, request bool, kind checkedKind) bool {
	node = c.view.unwrap(node)
	key := checkedNode{md: md, node: node, request: request, kind: kind}
	if node == nil || c.budget < 0 || c.checked[key] {
		return false
	}
	c.checked[key] = true
	return true
}

// warn reports a warning once at its place: a key that merge keys bring
// into several messages is written once.
func (c *protoChecker) warn(node *ast.StringNode, msg string) {
	at, seen := c.located[node]
	if !seen {
		at.r, at.ok = scalarRange(c.text, c.lines, node)
		c.located[node] = at
	}
	r := at.r
	if !at.ok || c.warned[warning{r, msg}] {
		return
	}
	c.warned[warning{r, msg}] = true
	c.diags = append(c.diags, Diagnostic{Range: r, Severity: DiagnosticSeverityWarning, Message: msg})
}
