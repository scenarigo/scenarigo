package lsp

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The document workloads below drive the handlers of a server the way a
// client does, through handleMessage with the parameters already encoded;
// the include walk calls the walk itself. Both measure the server only: its
// output goes to io.Discard.
//
// Run the benchmarks with
//
//	go test -run '^$' -bench . -benchmem ./internal/lsp/
//
// and TestAllocationBounds with -v to print what each workload allocates.

// generatedSizes are the sizes of the generated scenario files.
var generatedSizes = []struct {
	name string
	size int
}{
	{"10KiB", 10 << 10},
	{"100KiB", 100 << 10},
	{"1MiB", 1 << 20},
}

// generatedScenario returns a scenario file of at least size bytes, of http
// steps that use templates, bind vars and refer to the step before them (the
// first to itself).
func generatedScenario(size int) string {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\ntitle: generated\nvars:\n  host: example.com\nsteps:\n")
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, `  - id: s%d
    title: step %d
    protocol: http
    request:
      method: GET
      url: "http://{{vars.host}}/items/%d"
      header:
        Authorization: "Bearer {{vars.host}}"
    expect:
      code: OK
      body:
        id: "{{steps.s%d.result}}"
    bind:
      vars:
        last: "{{response.body.id}}"
`, i, i, i, max(i-1, 0))
	}
	return b.String()
}

// generatedWorkspace writes YAML files of about 2 KiB each, totalling at
// least size bytes, below dir. Every other file includes the next one, so
// that the include walk parses half of them.
func generatedWorkspace(tb testing.TB, dir string, size int) {
	tb.Helper()
	n := max(size/(2<<10), 1)
	for i := range n {
		var b strings.Builder
		b.WriteString("schemaVersion: scenario/v1\nsteps:\n")
		if i%2 == 0 {
			fmt.Fprintf(&b, "  - include: f%d.yaml\n", i+1)
		}
		for b.Len() < 2<<10 {
			b.WriteString("  - protocol: http\n    request:\n      method: GET\n      url: \"http://{{vars.host}}/\"\n")
		}
		name := filepath.Join(dir, fmt.Sprintf("d%d", i/50), fmt.Sprintf("f%d.yaml", i))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(b.String()), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
}

// exampleFile is a YAML file of the examples directory (a scenario, a config
// or a ytt values file), with the root of its workspace: the directory of
// its scenarigo.yaml.
type exampleFile struct {
	root, path, text string
}

func exampleFiles(tb testing.TB) []exampleFile {
	tb.Helper()
	examples := filepath.Join("..", "..", "examples")
	var files []exampleFile
	err := filepath.WalkDir(examples, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".yaml" {
			return err
		}
		root := filepath.Dir(p)
		for root != examples && !fileExists(filepath.Join(root, "scenarigo.yaml")) {
			root = filepath.Dir(root)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		files = append(files, exampleFile{root: absRoot, path: abs, text: string(data)})
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
	if len(files) == 0 {
		tb.Fatal("no example files")
	}
	return files
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// perfServer returns a server for the workspace at root that discards its
// output.
func perfServer(root string) *Server {
	return &Server{
		reader:  strings.NewReader(""),
		writer:  io.Discard,
		logger:  log.New(io.Discard, "", 0),
		docs:    newDocumentStore(),
		rootURI: pathToURI(root),
		folders: []string{pathToURI(root)},
	}
}

func perfRequest(tb testing.TB, method string, params any) *Request {
	tb.Helper()
	data, err := json.Marshal(params)
	if err != nil {
		tb.Fatal(err)
	}
	id := json.RawMessage("1")
	return &Request{JSONRPC: "2.0", ID: &id, Method: method, Params: data}
}

func perfNotification(tb testing.TB, method string, params any) *Request {
	tb.Helper()
	req := perfRequest(tb, method, params)
	req.ID = nil
	return req
}

func openRequest(tb testing.TB, uri, text string) *Request {
	tb.Helper()
	return perfNotification(tb, "textDocument/didOpen", DidOpenTextDocumentParams{
		TextDocument: TextDocumentItem{URI: uri, LanguageID: "yaml", Version: 1, Text: text},
	})
}

func closeRequest(tb testing.TB, uri string) *Request {
	tb.Helper()
	return perfNotification(tb, "textDocument/didClose", DidCloseTextDocumentParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
	})
}

// lastPosition returns the position of the last occurrence of needle in
// text, moved by offset bytes, and whether there is one. The texts here are
// ASCII, where bytes and UTF-16 code units are the same.
func lastPosition(text, needle string, offset int) (Position, bool) {
	i := strings.LastIndex(text, needle)
	if i < 0 {
		return Position{}, false
	}
	i += offset
	line := strings.Count(text[:i], "\n")
	return Position{Line: line, Character: i - (strings.LastIndex(text[:i], "\n") + 1)}, true
}

// An operation is one request or a few per document, on a server prepared
// by its setup.
type operation func()

// openOp opens and closes the documents: their parse, diagnostics and
// publication.
func openOp(tb testing.TB, srv *Server, uris, texts []string) operation {
	tb.Helper()
	var reqs []*Request
	for i := range uris {
		reqs = append(reqs, openRequest(tb, uris[i], texts[i]), closeRequest(tb, uris[i]))
	}
	return func() {
		for _, req := range reqs {
			srv.handleMessage(req)
		}
	}
}

// changeOp adds a "#" at the end of each open document and removes it again
// on the next call, as a client with full sync sends a keystroke.
func changeOp(tb testing.TB, srv *Server, uris, texts []string) operation {
	tb.Helper()
	var reqs [2][]*Request
	for i, uri := range uris {
		srv.handleMessage(openRequest(tb, uri, texts[i]))
		changed := texts[i] + "#"
		for j, text := range []string{changed, texts[i]} {
			reqs[j] = append(reqs[j], perfNotification(tb, "textDocument/didChange", DidChangeTextDocumentParams{
				TextDocument:   VersionedTextDocumentIdentifier{TextDocumentIdentifier: TextDocumentIdentifier{URI: uri}, Version: 2 + j},
				ContentChanges: []TextDocumentContentChangeEvent{{Text: text}},
			}))
		}
	}
	n := 0
	return func() {
		for _, req := range reqs[n%2] {
			srv.handleMessage(req)
		}
		n++
	}
}

// positionOp opens the documents and sends method at the last occurrence of
// needle in each, moved by offset; documents without one are left out. The
// parameters of hover are those of completion without a context.
func positionOp(tb testing.TB, srv *Server, method string, uris, texts []string, needle string, offset int) operation {
	tb.Helper()
	var reqs []*Request
	for i, uri := range uris {
		pos, ok := lastPosition(texts[i], needle, offset)
		if !ok {
			continue
		}
		srv.handleMessage(openRequest(tb, uri, texts[i]))
		reqs = append(reqs, perfRequest(tb, method, HoverParams{TextDocument: TextDocumentIdentifier{URI: uri}, Position: pos}))
	}
	if len(reqs) == 0 {
		tb.Fatalf("no %q in the documents", needle)
	}
	return func() {
		for _, req := range reqs {
			srv.handleMessage(req)
		}
	}
}

// includeWalkOp walks the workspace for the include index, which the server
// builds once per workspace, the first time diagnostics need the scenarios
// that include a file (often on an open).
func includeWalkOp(srv *Server, root string) operation {
	return func() {
		if srv.includeIndexes == nil {
			srv.includeIndexes = map[string]*includeIndex{}
		}
		srv.includeIndexes[root] = srv.buildIncludeIndex(root)
	}
}

// documentOps are the operations measured on a set of documents.
var documentOps = []struct {
	name string
	op   func(tb testing.TB, srv *Server, uris, texts []string) operation
}{
	{"open", openOp},
	{"change", changeOp},
	{"complete value", func(tb testing.TB, srv *Server, uris, texts []string) operation {
		tb.Helper()
		return positionOp(tb, srv, "textDocument/completion", uris, texts, "protocol: ", len("protocol: "))
	}},
	{"complete template", func(tb testing.TB, srv *Server, uris, texts []string) operation {
		tb.Helper()
		return positionOp(tb, srv, "textDocument/completion", uris, texts, "{{vars.", len("{{vars."))
	}},
	{"hover", func(tb testing.TB, srv *Server, uris, texts []string) operation {
		tb.Helper()
		return positionOp(tb, srv, "textDocument/hover", uris, texts, "protocol: ", 2)
	}},
}

// documentInput is a set of documents with the server they are opened in.
type documentInput struct {
	name  string
	setup func(tb testing.TB) (srv *Server, uris, texts []string)
}

func generatedInput(name string, size int) documentInput {
	return documentInput{name: name, setup: func(tb testing.TB) (*Server, []string, []string) {
		tb.Helper()
		root := tb.TempDir()
		return perfServer(root), []string{pathToURI(filepath.Join(root, "generated.yaml"))}, []string{generatedScenario(size)}
	}}
}

// examplesInput opens the files of all examples in one server, whose root is
// that of the first: files of other workspaces then see the scenarigo.yaml of
// the first, not their own, as when an editor opens them from another root.
var examplesInput = documentInput{name: "examples", setup: func(tb testing.TB) (*Server, []string, []string) {
	tb.Helper()
	files := exampleFiles(tb)
	var uris, texts []string
	for _, f := range files {
		uris = append(uris, pathToURI(f.path))
		texts = append(texts, f.text)
	}
	return perfServer(files[0].root), uris, texts
}}

func documentInputs() []documentInput {
	inputs := []documentInput{examplesInput}
	for _, s := range generatedSizes {
		inputs = append(inputs, generatedInput(s.name, s.size))
	}
	return inputs
}

func BenchmarkDocument(b *testing.B) {
	for _, op := range documentOps {
		for _, in := range documentInputs() {
			b.Run(op.name+"/"+in.name, func(b *testing.B) {
				srv, uris, texts := in.setup(b)
				run := op.op(b, srv, uris, texts)
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					run()
				}
			})
		}
	}
}

func BenchmarkIncludeWalk(b *testing.B) {
	b.Run("examples", func(b *testing.B) {
		root, err := filepath.Abs(filepath.Join("..", "..", "examples"))
		if err != nil {
			b.Fatal(err)
		}
		run := includeWalkOp(perfServer(root), root)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			run()
		}
	})
	for _, s := range generatedSizes {
		b.Run(s.name, func(b *testing.B) {
			root := b.TempDir()
			generatedWorkspace(b, root, s.size)
			run := includeWalkOp(perfServer(root), root)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				run()
			}
		})
	}
}

// allocation is what one call of an operation allocates.
type allocation struct {
	bytes, objects uint64
}

// measureAllocation returns the mean allocation of calls of op after a
// first call, which fills the caches a session keeps.
func measureAllocation(op operation) allocation {
	const calls = 5
	op()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range calls {
		op()
	}
	runtime.ReadMemStats(&after)
	return allocation{
		bytes:   (after.TotalAlloc - before.TotalAlloc) / calls,
		objects: (after.Mallocs - before.Mallocs) / calls,
	}
}

// TestAllocationBounds fails when an operation allocates more than its
// bound: a regression in the work done per keystroke shows here before
// anyone feels it. Allocation, unlike time, does not depend on the machine.
// The bounds are the values measured on darwin/arm64 with Go 1.26 plus a
// half; tighten one when an operation gets cheaper.
func TestAllocationBounds(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes allocations")
	}
	bounds := map[string]allocation{
		"open/examples":              {bytes: 4_300_000, objects: 67_000},
		"open/100KiB":                {bytes: 25_000_000, objects: 302_000},
		"change/examples":            {bytes: 7_100_000, objects: 97_000},
		"change/100KiB":              {bytes: 25_000_000, objects: 302_000},
		"complete value/examples":    {bytes: 273_000, objects: 2_400},
		"complete value/100KiB":      {bytes: 534_000, objects: 150},
		"complete template/examples": {bytes: 193_000, objects: 1_500},
		"complete template/100KiB":   {bytes: 506_000, objects: 160},
		"hover/examples":             {bytes: 224_000, objects: 2_500},
		"hover/100KiB":               {bytes: 38_000, objects: 620},
		"include walk/examples":      {bytes: 350_000, objects: 3_500},
		"include walk/100KiB":        {bytes: 7_700_000, objects: 142_000},
	}
	measured := map[string]allocation{}
	workloads := []string{"include walk/examples", "include walk/100KiB"}
	for _, op := range documentOps {
		workloads = append(workloads, op.name+"/examples", op.name+"/100KiB")
	}
	for _, op := range documentOps {
		for _, in := range []documentInput{examplesInput, generatedInput("100KiB", 100<<10)} {
			t.Run(op.name+"/"+in.name, func(t *testing.T) {
				srv, uris, texts := in.setup(t)
				measured[op.name+"/"+in.name] = measureAllocation(op.op(t, srv, uris, texts))
			})
		}
	}
	t.Run("include walk/examples", func(t *testing.T) {
		root, err := filepath.Abs(filepath.Join("..", "..", "examples"))
		if err != nil {
			t.Fatal(err)
		}
		measured["include walk/examples"] = measureAllocation(includeWalkOp(perfServer(root), root))
	})
	t.Run("include walk/100KiB", func(t *testing.T) {
		root := t.TempDir()
		generatedWorkspace(t, root, 100<<10)
		measured["include walk/100KiB"] = measureAllocation(includeWalkOp(perfServer(root), root))
	})
	for _, name := range slices.Sorted(maps.Keys(measured)) {
		got, bound := measured[name], bounds[name]
		t.Logf("%-28s %12d B/op %9d allocs/op (bound %d B, %d allocs)", name, got.bytes, got.objects, bound.bytes, bound.objects)
		if got.bytes > bound.bytes || got.objects > bound.objects {
			t.Errorf("%s allocates %d B in %d objects per call, over its bound of %d B in %d objects", name, got.bytes, got.objects, bound.bytes, bound.objects)
		}
	}
	for name := range bounds {
		if !slices.Contains(workloads, name) {
			t.Errorf("bound %q has no workload", name)
		}
	}
}

// TestRetainedHeap opens and closes documents many times next to one that
// stays open, and checks that the live heap does not grow with the number
// of documents a session has seen.
func TestRetainedHeap(t *testing.T) {
	root := t.TempDir()
	srv := perfServer(root)
	text := generatedScenario(100 << 10)
	srv.handleMessage(openRequest(t, pathToURI(filepath.Join(root, "open.yaml")), text))
	cycle := func(i int) {
		uri := pathToURI(filepath.Join(root, fmt.Sprintf("doc%d.yaml", i)))
		srv.handleMessage(openRequest(t, uri, text))
		srv.handleMessage(closeRequest(t, uri))
	}
	live := func() uint64 {
		// A sync.Pool keeps what it holds through one collection, in its
		// victim cache: go-yaml pools scanner contexts that hold the tokens of
		// the last parse, which then count as live once in a while.
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	const warmup, cycles = 10, 100
	for i := range warmup {
		cycle(i)
	}
	before := live()
	for i := range cycles {
		cycle(warmup + i)
	}
	after := live()
	// A leak of what one cycle parses would hold several MiB here.
	const slack = 1 << 20
	if after > before+slack {
		t.Errorf("live heap grew from %d B to %d B over %d documents opened and closed", before, after, cycles)
	}
	runtime.KeepAlive(srv)
}
