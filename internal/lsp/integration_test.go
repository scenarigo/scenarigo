package lsp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
)

// YAML that stops parsing while typing is an error, not the diagnostics of
// the last text that parsed at their old positions.
func TestEditorSession_YAMLStopsParsing(t *testing.T) {
	client := newRunningTestClient(t)
	uri := "file:///test.yaml"
	client.openDocument(uri, "schemaVersion: scenario/v1\ntitle: a\nsteps: []\n")
	client.sendNotification("textDocument/didChange", DidChangeTextDocumentParams{
		TextDocument:   VersionedTextDocumentIdentifier{TextDocumentIdentifier: TextDocumentIdentifier{URI: uri}, Version: 2},
		ContentChanges: []TextDocumentContentChangeEvent{{Text: "schemaVersion: scenario/v1\nbogus: 1\ntitle: [\n"}},
	})
	var n struct {
		Params PublishDiagnosticsParams `json:"params"`
	}
	if err := json.Unmarshal(client.readMessage(), &n); err != nil {
		t.Fatal(err)
	}
	if got := diagMessages(n.Params.Diagnostics); !slices.Equal(got, []string{"Invalid YAML syntax"}) {
		t.Errorf("got %v", got)
	}
}

func TestEditorSession_OpenEditComplete(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	client.initialize(1, root)

	// Open a document.
	docText := "schemaVersion: scenario/v1\ntitle: test\nsteps:\n  - title: step1\n    protocol: http\n    "
	client.openDocument(file("test.yaml"), docText)

	// Get completions.
	list := client.complete(2, file("test.yaml"), 5, 4)
	labels := labelSet(list.Items)
	if !labels["request"] {
		t.Errorf("expected 'request' in initial completions, got: %v", labelList(list.Items))
	}

	// Edit the document (add request key).
	newText := "schemaVersion: scenario/v1\ntitle: test\nsteps:\n  - title: step1\n    protocol: http\n    request:\n      "
	client.changeDocument(file("test.yaml"), 2, newText)

	// Completions should now show request fields.
	list = client.complete(3, file("test.yaml"), 6, 6)
	labels = labelSet(list.Items)
	if !labels["method"] {
		t.Errorf("expected 'method' after edit, got: %v", labelList(list.Items))
	}
}

func TestEditorSession_MultipleDocuments(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	client.initialize(1, root)

	// Open a scenario file.
	scenarioText := "schemaVersion: scenario/v1\ntitle: test\n"
	client.openDocument(file("scenario.yaml"), scenarioText)

	// Open a config file.
	configText := "schemaVersion: config/v1\n"
	client.openDocument(file("config.yaml"), configText)

	// Complete in scenario file.
	list1 := client.complete(2, file("scenario.yaml"), 2, 0)
	labels1 := labelSet(list1.Items)
	if !labels1["steps"] {
		t.Errorf("expected 'steps' in scenario completions, got: %v", labelList(list1.Items))
	}

	// Complete in config file.
	list2 := client.complete(3, file("config.yaml"), 1, 0)
	labels2 := labelSet(list2.Items)
	if !labels2["scenarios"] {
		t.Errorf("expected 'scenarios' in config completions, got: %v", labelList(list2.Items))
	}
}

func TestEditorSession_EditAndDiagnostics(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	client.initialize(1, root)

	// Open valid document.
	docText := "schemaVersion: scenario/v1\ntitle: test\n"
	diags := client.openDocumentAndGetDiagnostics(file("test.yaml"), docText)
	if len(diags.Diagnostics) > 0 {
		t.Errorf("expected no diagnostics for valid document, got: %v", diagMessages(diags.Diagnostics))
	}

	// Edit to introduce unknown key.
	badText := "schemaVersion: scenario/v1\ntitle: test\nbadKey: value\n"
	client.sendNotification("textDocument/didChange", DidChangeTextDocumentParams{
		TextDocument: VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: TextDocumentIdentifier{URI: file("test.yaml")},
			Version:                2,
		},
		ContentChanges: []TextDocumentContentChangeEvent{{Text: badText}},
	})
	// Wait and read diagnostics manually (not using changeDocument helper since we need raw notification).
	raw := client.readMessage()
	var notif Notification
	if err := json.Unmarshal(raw, &notif); err != nil {
		t.Fatalf("unmarshal notification: %v", err)
	}
	var updatedDiags PublishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &updatedDiags); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}

	found := false
	for _, d := range updatedDiags.Diagnostics {
		if d.Message == `unknown field "badKey"` {
			found = true
		}
	}
	if !found {
		t.Errorf("expected diagnostic for badKey after edit, got: %v", diagMessages(updatedDiags.Diagnostics))
	}
}

func TestEditorSession_CodeAction_DidYouMean(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	client.initialize(1, root)

	// Open document with a typo: "protocl" instead of "protocol".
	//nolint:misspell // the typo is the point of this test
	docText := "schemaVersion: scenario/v1\ntitle: test\nsteps:\n  - title: step1\n    protocl: http\n"
	diags := client.openDocumentAndGetDiagnostics(file("test.yaml"), docText)

	// Find the diagnostic for the unknown field.
	var unknownDiag *Diagnostic
	for i, d := range diags.Diagnostics {
		if d.Message == `unknown field "protocl"` { //nolint:misspell // see docText
			unknownDiag = &diags.Diagnostics[i]
			break
		}
	}
	if unknownDiag == nil {
		t.Fatalf("expected diagnostic for protocl, got: %v", diagMessages(diags.Diagnostics)) //nolint:misspell // see docText
	}

	// Request code actions with the diagnostic.
	resp := client.codeAction(2, file("test.yaml"), unknownDiag.Range, []Diagnostic{*unknownDiag})

	var actions []CodeAction
	if err := json.Unmarshal(resp, &actions); err != nil {
		t.Fatalf("unmarshal code actions: %v", err)
	}

	// Should suggest "protocol".
	found := false
	for _, a := range actions {
		if a.Title == `Did you mean "protocol"?` {
			found = true
			break
		}
	}
	if !found {
		titles := make([]string, len(actions))
		for i, a := range actions {
			titles[i] = a.Title
		}
		t.Errorf("expected 'Did you mean \"protocol\"?' in actions, got: %v", titles)
	}
}

func TestEditorSession_ForeignModelineSkipped(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	client.initialize(1, root)

	// Open a file with a yaml-language-server modeline.
	// The server should NOT store it and NOT send diagnostics.
	foreignText := "# yaml-language-server: $schema=https://json.schemastore.org/github-workflow\nname: CI\non: push\n"
	client.sendNotification("textDocument/didOpen", DidOpenTextDocumentParams{
		TextDocument: TextDocumentItem{
			URI:        file("workflow.yaml"),
			LanguageID: "yaml",
			Version:    1,
			Text:       foreignText,
		},
	})

	// No diagnostics notification should be sent.
	// Verify by requesting completion — should return empty since doc is not in store.
	list := client.complete(2, file("workflow.yaml"), 2, 0)
	if len(list.Items) != 0 {
		t.Errorf("expected no completions for foreign modeline file, got: %v", labelList(list.Items))
	}
}

// TestEditorSession_FullWorkflow simulates a realistic editor workflow:
// initialize → open → diagnostics → hover → symbols → references → close → shutdown.
func TestEditorSession_FullWorkflow(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)

	// Initialize and verify capabilities.
	initResult := client.initialize(1, root)
	if initResult.Capabilities.CompletionProvider == nil {
		t.Fatal("expected completion provider")
	}
	if !initResult.Capabilities.HoverProvider {
		t.Error("expected hover provider")
	}
	if !initResult.Capabilities.DefinitionProvider {
		t.Error("expected definition provider")
	}
	if !initResult.Capabilities.DocumentSymbolProvider {
		t.Error("expected document symbol provider")
	}
	if !initResult.Capabilities.CodeActionProvider {
		t.Error("expected code action provider")
	}
	if !initResult.Capabilities.ReferencesProvider {
		t.Error("expected references provider")
	}

	// Open a scenario with vars and template references.
	docText := "schemaVersion: scenario/v1\ntitle: integration test\nvars:\n  token: abc123\nsteps:\n  - id: login\n    title: login\n    protocol: http\n    request:\n      method: POST\n      url: http://example.com/login\n      header:\n        Authorization: 'Bearer {{vars.token}}'\n"
	diags := client.openDocumentAndGetDiagnostics(file("test.yaml"), docText)
	if len(diags.Diagnostics) != 0 {
		t.Errorf("expected no diagnostics, got: %v", diagMessages(diags.Diagnostics))
	}

	// Completion.
	list := client.complete(2, file("test.yaml"), 12, 8)
	_ = list // verify no panic

	// Hover on "protocol".
	hoverResp := client.hover(3, file("test.yaml"), 7, 6)
	var hoverResult Hover
	if err := json.Unmarshal(hoverResp, &hoverResult); err != nil {
		t.Fatalf("unmarshal hover: %v", err)
	}
	if hoverResult.Contents.Value == "" {
		t.Error("expected non-empty hover content for 'protocol'")
	}

	// Document symbols.
	symResp := client.documentSymbol(4, file("test.yaml"))
	var symbols []DocumentSymbol
	if err := json.Unmarshal(symResp, &symbols); err != nil {
		t.Fatalf("unmarshal symbols: %v", err)
	}
	names := collectSymbolNames(symbols)
	if !names["title"] || !names["vars"] || !names["steps"] {
		t.Errorf("expected title, vars, steps in symbols, got: %v", symbolNameList(symbols))
	}

	// References on "token" (line 3, char 4 = the key "token" under vars).
	refsResp := client.references(5, file("test.yaml"), 3, 4)
	var locs []Location
	if err := json.Unmarshal(refsResp, &locs); err != nil {
		t.Fatalf("unmarshal locations: %v", err)
	}
	if len(locs) < 2 {
		t.Errorf("expected at least 2 references (decl + usage), got %d", len(locs))
	}

	// Close document.
	client.closeDocument(file("test.yaml"))

	// Shutdown.
	client.shutdown(6)
}

// TestEditorSession_PluginExportCompletion verifies that plugin export completion
// includes signatures and doc comments from Go source.
func TestEditorSession_PluginExportCompletion(t *testing.T) {
	tmpDir := t.TempDir()

	// Write config file.
	configContent := "schemaVersion: config/v1\nplugins:\n  myplugin.so:\n    src: ./plugin/src\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "scenarigo.yaml"), []byte(configContent), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// Write plugin Go source.
	srcDir := filepath.Join(tmpDir, "plugin", "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	goSrc := `package main

// CreateClient creates a new test client connected to the given address.
func CreateClient(ctx interface{}, addr string) interface{} { return nil }

// DefaultTimeout is the default timeout for requests.
var DefaultTimeout int
`
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte(goSrc), 0o600); err != nil {
		t.Fatalf("write go source: %v", err)
	}

	client := newRunningTestClient(t)

	rootURI := "file://" + tmpDir
	client.initialize(1, rootURI)

	// Open a scenario that uses {{plugins.myplugin.
	docText := "schemaVersion: scenario/v1\nplugins:\n  myplugin: myplugin.so\nsteps:\n  - title: step1\n    request:\n      client: '{{plugins.myplugin.'\n"
	uri := "file://" + filepath.Join(tmpDir, "test.yaml")
	client.openDocument(uri, docText)

	// Complete at the cursor position (line 6, after "myplugin.").
	list := client.complete(2, uri, 6, 34)

	// Verify labels.
	labels := labelSet(list.Items)
	if !labels["CreateClient"] {
		t.Errorf("expected CreateClient in completions, got: %v", labelList(list.Items))
	}
	if !labels["DefaultTimeout"] {
		t.Errorf("expected DefaultTimeout in completions, got: %v", labelList(list.Items))
	}

	// Verify signature and doc for CreateClient.
	for _, item := range list.Items {
		if item.Label == "CreateClient" {
			if item.Detail == "" {
				t.Error("expected Detail (signature) for CreateClient, got empty")
			}
			if item.Kind != CompletionItemKindFunction {
				t.Errorf("expected Function kind for CreateClient, got %d", item.Kind)
			}
			if item.Documentation == "" {
				t.Error("expected Documentation (doc comment) for CreateClient, got empty")
			}
			break
		}
	}

	// Verify DefaultTimeout is a variable.
	for _, item := range list.Items {
		if item.Label == "DefaultTimeout" {
			if item.Kind != CompletionItemKindVariable {
				t.Errorf("expected Variable kind for DefaultTimeout, got %d", item.Kind)
			}
			break
		}
	}
}

// TestEditorSession_PositionEncoding checks that columns after multibyte
// characters are exchanged in the negotiated unit: UTF-16 code units by
// default, bytes when the client offers utf-8.
func TestEditorSession_PositionEncoding(t *testing.T) {
	const (
		docText        = "schemaVersion: scenario/v1\nsteps:\n  - {title: 日本語, protocol: http, badKey: 1}\n"
		beforeProtocol = "  - {title: 日本語, "
		beforeBadKey   = beforeProtocol + "protocol: http, "
	)
	tests := []struct {
		name     string
		offered  []string
		encoding string
		col      func(prefix string) int
	}{
		{
			name:     "utf-16 by default",
			encoding: "utf-16",
			col:      func(prefix string) int { return len(utf16.Encode([]rune(prefix))) },
		},
		{
			name:     "utf-8 when offered",
			offered:  []string{"utf-8", "utf-16"},
			encoding: "utf-8",
			col:      func(prefix string) int { return len(prefix) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newRunningTestClient(t)
			root, file := newWorkspace(t)

			result := client.initializeWith(1, InitializeParams{
				RootURI:      root,
				Capabilities: ClientCapabilities{General: &GeneralClientCapabilities{PositionEncodings: tt.offered}},
			})
			if result.Capabilities.PositionEncoding != tt.encoding {
				t.Fatalf("positionEncoding = %q, want %q", result.Capabilities.PositionEncoding, tt.encoding)
			}

			uri := file("test.yaml")
			diags := client.openDocumentAndGetDiagnostics(uri, docText)
			var badKey *Diagnostic
			for i := range diags.Diagnostics {
				if strings.Contains(diags.Diagnostics[i].Message, "badKey") {
					badKey = &diags.Diagnostics[i]
				}
			}
			if badKey == nil {
				t.Fatalf("no diagnostic for badKey: %v", diagMessages(diags.Diagnostics))
			}
			want := Range{
				Start: Position{Line: 2, Character: tt.col(beforeBadKey)},
				End:   Position{Line: 2, Character: tt.col(beforeBadKey) + len("badKey")},
			}
			if badKey.Range != want {
				t.Errorf("badKey range = %+v, want %+v", badKey.Range, want)
			}

			hoverResp := client.hover(2, uri, 2, tt.col(beforeProtocol))
			if !strings.Contains(string(hoverResp), "**protocol**") {
				t.Errorf("hover at the protocol key = %s", hoverResp)
			}
		})
	}
}

// TestEditorSession_EncodedWorkspaceURI checks that features reading files from
// disk work when the workspace path needs percent-encoding in URIs.
func TestEditorSession_EncodedWorkspaceURI(t *testing.T) {
	client := newRunningTestClient(t)
	dir := filepath.Join(t.TempDir(), "my project 日本")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "schemaVersion: config/v1\nvars:\n  configVar: from-config\n"
	if err := os.WriteFile(filepath.Join(dir, "scenarigo.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "included.yaml"), []byte("title: included\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := pathToURI(dir)
	if !strings.Contains(root, "%20") {
		t.Fatalf("root URI is not percent-encoded: %s", root)
	}
	client.initialize(1, root)

	uri := root + "/test.yaml"
	docText := "schemaVersion: scenario/v1\ntitle: test\nsteps:\n  - include: included.yaml\n    vars:\n      x: '{{vars.'\n"
	client.openDocument(uri, docText)

	list := client.complete(2, uri, 5, 17)
	if labels := labelList(list.Items); !slices.Contains(labels, "configVar") {
		t.Errorf("expected configVar from scenarigo.yaml in completions, got %v", labels)
	}

	var loc Location
	if err := json.Unmarshal(client.definition(3, uri, 3, 15), &loc); err != nil {
		t.Fatalf("decode definition: %v", err)
	}
	if want := root + "/included.yaml"; loc.URI != want {
		t.Errorf("definition URI = %q, want %q", loc.URI, want)
	}

	// An open scenarigo.yaml buffer must win over the file on disk even when
	// the client encodes its URI differently (Neovim uses lowercase hex).
	lowerHex := regexp.MustCompile(`%[0-9A-F]{2}`)
	configURI := lowerHex.ReplaceAllStringFunc(root+"/scenarigo.yaml", strings.ToLower)
	if configURI == root+"/scenarigo.yaml" {
		t.Fatalf("expected an upper-case escape in %s", root)
	}
	client.openDocument(configURI, "schemaVersion: config/v1\nvars:\n  bufferOnlyVar: 1\n")
	list = client.complete(4, uri, 5, 17)
	if labels := labelList(list.Items); !slices.Contains(labels, "bufferOnlyVar") {
		t.Errorf("expected bufferOnlyVar from the open buffer in completions, got %v", labels)
	}
}

// TestEditorSession_TemplateTriggerCharacters checks completion requests
// triggered by "{" and ".": inside a template expression they offer
// candidates, and elsewhere they offer nothing, because a client replaces the
// text after the trigger character only and would garble a file path or a
// value accepted from the list.
func TestEditorSession_TemplateTriggerCharacters(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	if err := os.WriteFile(filepath.Join(uriToPath(root), "steps.yaml"), []byte("title: included\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	client.initialize(1, root)

	tests := []struct {
		name    string
		doc     string // $0 marks the cursor, right after the trigger character
		trigger string
		want    string // a label that must be offered; empty means no candidates
	}{
		{name: "first brace", doc: "schemaVersion: scenario/v1\nsteps:\n  - request:\n      url: '{$0'\n", trigger: "{"},
		{name: "template start", doc: "schemaVersion: scenario/v1\nsteps:\n  - request:\n      url: '{{$0'\n", trigger: "{", want: "vars"},
		{name: "template dot", doc: "schemaVersion: scenario/v1\nvars:\n  token: abc\nsteps:\n  - request:\n      url: '{{vars.$0'\n", trigger: ".", want: "token"},
		{name: "url", doc: "schemaVersion: scenario/v1\nsteps:\n  - request:\n      url: http://example.$0\n", trigger: "."},
		{name: "include file name", doc: "schemaVersion: scenario/v1\nsteps:\n  - include: steps.$0\n", trigger: "."},
		{name: "include relative path", doc: "schemaVersion: scenario/v1\nsteps:\n  - include: .$0\n", trigger: "."},
		{name: "scenarios item", doc: "schemaVersion: config/v1\nscenarios:\n  - steps.$0\n", trigger: "."},
		{name: "bool value", doc: "schemaVersion: config/v1\noutput:\n  verbose: .$0\n", trigger: "."},
		{name: "flow mapping", doc: "schemaVersion: scenario/v1\nsteps:\n  - request: {$0\n", trigger: "{"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, line, char, ok := parseCursorMarker(tt.doc)
			if !ok {
				t.Fatal("no cursor marker")
			}
			uri := file(fmt.Sprintf("test%d.yaml", i))
			client.openDocument(uri, text)
			list := client.completeWith(i+2, CompletionParams{
				TextDocument: TextDocumentIdentifier{URI: uri},
				Position:     Position{Line: line, Character: char},
				Context:      &CompletionContext{TriggerKind: CompletionTriggerKindTriggerCharacter, TriggerCharacter: tt.trigger},
			})
			labels := labelList(list.Items)
			if tt.want == "" {
				if len(labels) != 0 {
					t.Errorf("expected no completions, got %v", labels)
				}
				return
			}
			if !slices.Contains(labels, tt.want) {
				t.Errorf("expected %q in completions, got %v", tt.want, labels)
			}
		})
	}

	// Invoking completion explicitly still offers file names.
	uri := file("invoked.yaml")
	text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nsteps:\n  - include: st$0\n")
	client.openDocument(uri, text)
	list := client.completeWith(100, CompletionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: char},
		Context:      &CompletionContext{TriggerKind: CompletionTriggerKindInvoked},
	})
	if labels := labelList(list.Items); !slices.Contains(labels, "steps.yaml") {
		t.Errorf("expected steps.yaml for an invoked completion, got %v", labels)
	}
}

// TestEditorSession_ExamplesHaveNoErrorsOrWarnings opens every YAML file under
// examples/ with its example directory as the workspace root, so that
// scenarigo.yaml is found as in a real session, and requires that none of
// these working scenarios gets an error or a warning. scenarigo reads a file
// without schemaVersion as scenario/v1 while the server stays silent on it,
// so such a scenario is checked with the version added; ytt data files
// (*.ytt.yaml without schemaVersion) are not scenarios and are skipped.
func TestEditorSession_ExamplesHaveNoErrorsOrWarnings(t *testing.T) {
	examplesDir := filepath.Join("..", "..", "examples")
	configs, err := filepath.Glob(filepath.Join(examplesDir, "*", "scenarigo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) == 0 {
		t.Fatal("no examples found")
	}
	opened := 0
	for _, config := range configs {
		dir, err := filepath.Abs(filepath.Dir(config))
		if err != nil {
			t.Fatal(err)
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			client := newRunningTestClient(t)
			client.initialize(1, pathToURI(dir))
			err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(path) != ".yaml" {
					return err
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(dir, path)
				text, added := string(data), 0
				if !strings.Contains(text, "schemaVersion:") {
					if strings.HasSuffix(path, ".ytt.yaml") {
						t.Logf("%s: ytt data file, skipped", rel)
						return nil
					}
					text, added = "schemaVersion: scenario/v1\n"+text, 1
					t.Logf("%s: checked with schemaVersion: scenario/v1 added", rel)
				}
				diags := client.openDocumentAndGetDiagnostics(pathToURI(path), text)
				opened++
				for _, d := range diags.Diagnostics {
					if d.Severity == DiagnosticSeverityError || d.Severity == DiagnosticSeverityWarning {
						t.Errorf("%s:%d:%d: severity %d: %s", rel, d.Range.Start.Line+1-added, d.Range.Start.Character+1, d.Severity, d.Message)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	if opened == 0 {
		t.Fatal("no example files were opened")
	}
}

// TestEditorSession_ConfigChangeRepublishes checks that editing scenarigo.yaml
// updates the diagnostics of the open scenarios that use its names.
func TestEditorSession_ConfigChangeRepublishes(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	client.initialize(1, root)

	scenario := file("test.yaml")
	diags := client.openDocumentAndGetDiagnostics(scenario, "schemaVersion: scenario/v1\nsteps:\n  - protocol: http\n    request:\n      method: GET\n      url: '{{vars.host}}'\n")
	if len(diags.Diagnostics) != 1 {
		t.Fatalf("expected the undefined vars.host, got %v", diagMessages(diags.Diagnostics))
	}

	config := file("scenarigo.yaml")
	client.sendNotification("textDocument/didOpen", DidOpenTextDocumentParams{
		TextDocument: TextDocumentItem{URI: config, LanguageID: "yaml", Version: 1, Text: "schemaVersion: config/v1\nvars:\n  host: localhost\n"},
	})
	// Collect the notifications that arrive before the response to a request.
	client.sendRequest(2, "textDocument/hover", HoverParams{TextDocument: TextDocumentIdentifier{URI: config}})
	got := map[string]PublishDiagnosticsParams{}
	for {
		raw := client.readMessage()
		if !isNotification(raw) {
			break
		}
		var n struct {
			Params PublishDiagnosticsParams `json:"params"`
		}
		if err := json.Unmarshal(raw, &n); err != nil {
			t.Fatal(err)
		}
		got[n.Params.URI] = n.Params
	}
	if p, ok := got[scenario]; !ok {
		t.Fatalf("diagnostics of %s were not published again; got %v", scenario, got)
	} else if len(p.Diagnostics) != 0 {
		t.Errorf("expected no diagnostics once scenarigo.yaml defines vars.host, got %v", diagMessages(p.Diagnostics))
	}
}

// TestEditorSession_IncludeIndex checks that the scenarios including a file
// come from one walk of the workspace, updated from the open buffers.
func TestEditorSession_IncludeIndex(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	client.initialize(1, root)

	child := file("child.yaml")
	childText := "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n"
	diags := client.openDocumentAndGetDiagnostics(child, childText)
	if len(diags.Diagnostics) != 1 {
		t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
	}

	// A file written on disk after the walk is not seen until it is opened.
	parentText := "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: child.yaml\n"
	if err := os.WriteFile(uriToPath(file("parent.yaml")), []byte(parentText), 0o600); err != nil {
		t.Fatal(err)
	}
	change := func(version int) PublishDiagnosticsParams {
		t.Helper()
		client.sendNotification("textDocument/didChange", DidChangeTextDocumentParams{
			TextDocument:   VersionedTextDocumentIdentifier{TextDocumentIdentifier: TextDocumentIdentifier{URI: child}, Version: version},
			ContentChanges: []TextDocumentContentChangeEvent{{Text: childText}},
		})
		return client.readDiagnostics(child)
	}
	if p := change(2); len(p.Diagnostics) != 1 {
		t.Errorf("the workspace was walked again on a change: got %v", diagMessages(p.Diagnostics))
	}
	client.openDocument(file("parent.yaml"), parentText)
	if p := client.readDiagnostics(child); len(p.Diagnostics) != 0 {
		t.Errorf("expected no diagnostics once the including buffer is open, got %v", diagMessages(p.Diagnostics))
	}

	// Unsaved edits of a closed buffer are dropped: the file on disk counts again.
	client.changeDocument(file("parent.yaml"), 2, "schemaVersion: scenario/v1\nsteps: []\n")
	if p := client.readDiagnostics(child); len(p.Diagnostics) != 1 {
		t.Errorf("expected the undeclared plugin while the buffer drops the include, got %v", diagMessages(p.Diagnostics))
	}
	client.closeDocument(file("parent.yaml"))
	if p := client.readDiagnostics(child); len(p.Diagnostics) != 0 {
		t.Errorf("expected the file on disk to count after the buffer is closed, got %v", diagMessages(p.Diagnostics))
	}
}

// A scenario whose bind reads the names of the included one follows its edits.
func TestEditorSession_IncludingScenarioFollowsIncludedOne(t *testing.T) {
	root := t.TempDir()
	file := func(name string) string { return pathToURI(filepath.Join(root, name)) }
	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(root))

	child := file("child.yaml")
	client.openDocument(child, "schemaVersion: scenario/v1\nsteps: []\n")
	parent := file("parent.yaml")
	parentText := "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n    bind:\n      vars:\n        a: '{{steps.s.result}}'\n"
	diags := client.openDocumentAndGetDiagnostics(parent, parentText)
	if len(diags.Diagnostics) != 1 {
		t.Fatalf("expected the unknown step, got %v", diagMessages(diags.Diagnostics))
	}
	client.changeDocument(child, 2, "schemaVersion: scenario/v1\nsteps:\n  - id: s\n    include: x.yaml\n")
	if p := client.readDiagnostics(parent); len(p.Diagnostics) != 0 {
		t.Errorf("expected the step of the included scenario, got %v", diagMessages(p.Diagnostics))
	}
}

// Includes may form a cycle and chains have no fixed depth.
func TestEditorSession_IncludeChain(t *testing.T) {
	root := t.TempDir()
	file := func(name string) string { return filepath.Join(root, name) }
	const depth = 8
	for i := range depth {
		text := "schemaVersion: scenario/v1\nsteps:\n  - include: f" + strconv.Itoa(i+1) + ".yaml\n"
		if i == 0 {
			text = "schemaVersion: scenario/v1\nvars:\n  top: 1\nsteps:\n  - include: f1.yaml\n"
		}
		if err := os.WriteFile(file("f"+strconv.Itoa(i)+".yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	back := "schemaVersion: scenario/v1\nsteps:\n  - include: f0.yaml\n"
	if err := os.WriteFile(file("back.yaml"), []byte(back), 0o600); err != nil {
		t.Fatal(err)
	}
	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(root))

	last := pathToURI(file("f" + strconv.Itoa(depth) + ".yaml"))
	text := "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.top}}{{vars.nope}}'\nsteps:\n  - include: f0.yaml\n"
	diags := client.openDocumentAndGetDiagnostics(last, text)
	if len(diags.Diagnostics) != 1 {
		t.Fatalf("expected only vars.nope, got %v", diagMessages(diags.Diagnostics))
	}
}

// A workspace that cannot be read whole does not prove a name undefined, and a
// FIFO among its files does not stop the walk.
func TestEditorSession_IncludeIndexBounds(t *testing.T) {
	fill := strings.Repeat("# padding padding padding padding\n", (maxScannedFileSize-1)/35)
	padding := func(dir string) {
		for i := range maxIncludeScanBytes/maxScannedFileSize + 1 {
			if err := os.WriteFile(filepath.Join(dir, "big"+strconv.Itoa(i)+".yaml"), []byte(fill), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, setup := range map[string]func(dir string){
		"a FIFO": func(dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "a-pipe.yaml"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"an oversized file": func(dir string) {
			if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(strings.Repeat(" ", maxScannedFileSize+1)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"too many bytes": padding,
		"too many entries": func(dir string) {
			for i := range maxIncludeScanEntries {
				if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(i)), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) { checkBoundedWorkspace(t, setup) })
	}
}

func checkBoundedWorkspace(t *testing.T, setup func(dir string)) {
	t.Helper()
	root := t.TempDir()
	setup(root)
	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(root))

	uri := pathToURI(filepath.Join(root, "open.yaml"))
	done := make(chan PublishDiagnosticsParams, 1)
	go func() {
		done <- client.openDocumentAndGetDiagnostics(uri, "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.nope}}{{plugins.nope.x}}'\n")
	}()
	select {
	case diags := <-done:
		if len(diags.Diagnostics) != 0 {
			t.Errorf("expected no diagnostics, got %v", diagMessages(diags.Diagnostics))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the workspace walk did not finish")
	}
}

// A workspace root with a trailing slash is the same root.
func TestEditorSession_RootWithTrailingSlash(t *testing.T) {
	root := t.TempDir()
	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(root)+"/")
	child := pathToURI(filepath.Join(root, "child.yaml"))
	text := "schemaVersion: scenario/v1\nvars:\n  a: '{{plugins.p.F}}'\n"
	if diags := client.openDocumentAndGetDiagnostics(child, text); len(diags.Diagnostics) != 1 {
		t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
	}
	client.openDocument(pathToURI(filepath.Join(root, "parent.yaml")), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: child.yaml\n")
	if p := client.readDiagnostics(child); len(p.Diagnostics) != 0 {
		t.Errorf("expected the plugin of the including buffer, got %v", diagMessages(p.Diagnostics))
	}
}

// Without a workspace the scenarios that include a file are not known.
func TestEditorSession_NoWorkspace(t *testing.T) {
	client := newRunningTestClient(t)
	text := "schemaVersion: scenario/v1\nvars:\n  a: '{{plugins.p.F}}{{vars.v}}{{steps.s.result}}'\n"
	diags := client.openDocumentAndGetDiagnostics("file:///test.yaml", text)
	if len(diags.Diagnostics) != 1 {
		t.Errorf("expected only the unknown step, got %v", diagMessages(diags.Diagnostics))
	}
}

// An including scenario that does not parse may define any name.
func TestEditorSession_IncluderStopsParsing(t *testing.T) {
	root := t.TempDir()
	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(root))
	child := pathToURI(filepath.Join(root, "child.yaml"))
	parent := pathToURI(filepath.Join(root, "parent.yaml"))
	client.openDocument(parent, "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: child.yaml\n")
	text := "schemaVersion: scenario/v1\nvars:\n  a: '{{plugins.p.F}}'\n"
	if diags := client.openDocumentAndGetDiagnostics(child, text); len(diags.Diagnostics) != 0 {
		t.Fatalf("expected the plugin of the including scenario, got %v", diagMessages(diags.Diagnostics))
	}
	client.changeDocument(parent, 2, "schemaVersion: scenario/v1\nsteps: [\n")
	if p := client.readDiagnostics(child); len(p.Diagnostics) != 0 {
		t.Errorf("expected no diagnostics, got %v", diagMessages(p.Diagnostics))
	}
}

// TestEditorSession_Rename applies the edits of a rename and checks the
// resulting text, and that the capability follows the client's prepareSupport.
func TestEditorSession_Rename(t *testing.T) {
	t.Run("capability", func(t *testing.T) {
		for _, prepare := range []bool{false, true} {
			client := newRunningTestClient(t)
			root, _ := newWorkspace(t)
			result := client.initializeWith(1, InitializeParams{
				RootURI: root,
				Capabilities: ClientCapabilities{TextDocument: &TextDocumentClientCapabilities{
					Rename: &RenameClientCapabilities{PrepareSupport: prepare},
				}},
			})
			got, _ := json.Marshal(result.Capabilities.RenameProvider)
			want := "true"
			if prepare {
				want = `{"prepareProvider":true}`
			}
			if string(got) != want {
				t.Errorf("prepareSupport %v: renameProvider = %s, want %s", prepare, got, want)
			}
		}
	})

	t.Run("no workspace root", func(t *testing.T) {
		client := newRunningTestClient(t)
		client.initialize(1, "")
		uri := pathToURI(filepath.Join(t.TempDir(), "test.yaml"))
		client.openDocument(uri, "schemaVersion: scenario/v1\nvars:\n  user: alice\n")
		_, respErr := client.rename(2, uri, 2, 3, "account")
		if respErr == nil || !strings.Contains(respErr.Message, "workspace root") {
			t.Errorf("expected a refusal without a workspace root, got %v", respErr)
		}
	})

	// A file the walk cannot read may be a scenario that includes this one.
	t.Run("incomplete workspace walk", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		if err := syscall.Mkfifo(filepath.Join(uriToPath(root), "a-pipe.yaml"), 0o600); err != nil {
			t.Fatal(err)
		}
		client.initialize(1, root)
		uri := file("child.yaml")
		client.openDocument(uri, "schemaVersion: scenario/v1\nvars:\n  user: alice\nsteps:\n  - id: login\n    protocol: http\n")
		for _, pos := range []Position{{Line: 2, Character: 3}, {Line: 4, Character: 9}} {
			_, respErr := client.rename(2, uri, pos.Line, pos.Character, "account")
			if respErr == nil || !strings.Contains(respErr.Message, "could not be fully searched") {
				t.Errorf("line %d: expected a refusal for an incomplete walk, got %v", pos.Line, respErr)
			}
		}
	})

	// The scenarios that include a file outside the workspace root are not
	// searched.
	// "a2" starts with the name of the root "a" but is not under it.
	for _, outside := range []string{"b", "a2"} {
		t.Run("outside the workspace root in "+outside, func(t *testing.T) {
			ws := t.TempDir()
			for _, dir := range []string{"a", outside} {
				if err := os.Mkdir(filepath.Join(ws, dir), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			parent := "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n    bind:\n      vars:\n        status: '{{steps.login.result}}'\n"
			if err := os.WriteFile(filepath.Join(ws, outside, "parent.yaml"), []byte(parent), 0o600); err != nil {
				t.Fatal(err)
			}
			client := newRunningTestClient(t)
			client.initialize(1, pathToURI(filepath.Join(ws, "a")))
			uri := pathToURI(filepath.Join(ws, outside, "child.yaml"))
			client.openDocument(uri, "schemaVersion: scenario/v1\nsteps:\n  - id: login\n    protocol: http\n")
			_, respErr := client.rename(2, uri, 2, 9, "signin")
			if respErr == nil || !strings.Contains(respErr.Message, "outside the workspace") {
				t.Errorf("expected a refusal outside the workspace root, got %v", respErr)
			}
		})
	}

	t.Run("edits", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		client.initialize(1, root)
		uri := file("test.yaml")
		text := "schemaVersion: scenario/v1\n" +
			"vars:\n" +
			"  user: 日本\n" +
			"steps:\n" +
			"  - id: login\n" +
			"    protocol: http\n" +
			"    request:\n" +
			"      method: GET\n" +
			"      url: '日本/{{vars.user}}/{{size(vars.user) ?? vars.username}}'\n" +
			"    bind:\n" +
			"      vars:\n" +
			"        user: '{{response.body.user}}'\n"
		want := strings.ReplaceAll(strings.ReplaceAll(text, "vars.user}", "vars.account}"), "vars.user)", "vars.account)")
		want = strings.Replace(want, "  user: 日本", "  account: 日本", 1)
		want = strings.Replace(want, "        user: '{{response", "        account: '{{response", 1)
		client.openDocument(uri, text)

		resp, respErr := client.rename(2, uri, 8, len(utf16.Encode([]rune("      url: '日本/{{vars.u"))), "account")
		if respErr != nil {
			t.Fatalf("rename: %s", respErr.Message)
		}
		var edit WorkspaceEdit
		if err := json.Unmarshal(resp, &edit); err != nil {
			t.Fatal(err)
		}
		if got := applyEdits(t, text, edit.Changes[uri]); got != want {
			t.Errorf("after rename:\n%s\nwant:\n%s", got, want)
		}
	})
}

// applyEdits applies non-overlapping single-line edits whose characters
// count UTF-16 code units.
func applyEdits(t *testing.T, text string, edits []TextEdit) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	slices.SortFunc(edits, func(a, b TextEdit) int { return -compareRanges(a.Range, b.Range) })
	for _, e := range edits {
		if e.Range.Start.Line != e.Range.End.Line {
			t.Fatalf("multi-line edit %+v", e.Range)
		}
		units := utf16.Encode([]rune(lines[e.Range.Start.Line]))
		before := string(utf16.Decode(units[:e.Range.Start.Character]))
		after := string(utf16.Decode(units[e.Range.End.Character:]))
		lines[e.Range.Start.Line] = before + e.NewText + after
	}
	return strings.Join(lines, "\n")
}

// sync sends a request and returns what the server sent before answering
// it: the last diagnostics published for each URI and the requests the
// server made.
func (c *testClient) sync(id int) (map[string]PublishDiagnosticsParams, []Request) {
	c.t.Helper()
	c.sendRequest(id, "shutdownCheck/ping", struct{}{})
	diags := map[string]PublishDiagnosticsParams{}
	var requests []Request
	for {
		raw := c.readMessage()
		var msg Request
		if err := json.Unmarshal(raw, &msg); err != nil {
			c.t.Fatalf("unmarshal message: %v", err)
		}
		switch {
		case msg.Method == "":
			if msg.ID == nil || string(*msg.ID) != strconv.Itoa(id) {
				c.t.Fatalf("unexpected response %s while waiting for %d", raw, id)
			}
			return diags, requests // the answer to the ping
		case msg.ID != nil:
			requests = append(requests, msg)
		case msg.Method == "textDocument/publishDiagnostics":
			var p PublishDiagnosticsParams
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				c.t.Fatalf("unmarshal diagnostics: %v", err)
			}
			diags[p.URI] = p
		}
	}
}

func (c *testClient) watchedFilesChanged(changes ...FileEvent) {
	c.t.Helper()
	c.sendNotification("workspace/didChangeWatchedFiles", DidChangeWatchedFilesParams{Changes: changes})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestEditorSession_WatchedFiles checks that changes on disk reported by
// workspace/didChangeWatchedFiles update the open documents.
func TestEditorSession_WatchedFiles(t *testing.T) {
	t.Run("scenarigo.yaml", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		client.initialize(1, root)
		scenario := file("test.yaml")
		diags := client.openDocumentAndGetDiagnostics(scenario, "schemaVersion: scenario/v1\nsteps:\n  - protocol: http\n    request:\n      method: GET\n      url: '{{vars.host}}'\n")
		if len(diags.Diagnostics) != 1 {
			t.Fatalf("expected the undefined vars.host, got %v", diagMessages(diags.Diagnostics))
		}

		writeFile(t, uriToPath(file("scenarigo.yaml")), "schemaVersion: config/v1\nvars:\n  host: localhost\n")
		client.watchedFilesChanged(FileEvent{URI: file("scenarigo.yaml"), Type: FileChangeTypeCreated})
		got, _ := client.sync(2)
		if p, ok := got[scenario]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s to be published again without diagnostics, got %v", scenario, got)
		}
	})

	t.Run("plugin source", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		dir := uriToPath(root)
		writeFile(t, filepath.Join(dir, "scenarigo.yaml"), "schemaVersion: config/v1\nplugins:\n  p.so:\n    src: ./plugin\n")
		src := filepath.Join(dir, "plugin", "main.go")
		writeFile(t, src, "package main\n\nfunc Old() {}\n")
		client.initialize(1, root)
		uri := file("test.yaml")
		text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - request:\n      client: '{{plugins.p.$0'\n")
		client.openDocument(uri, text)
		if labels := labelList(client.complete(2, uri, line, char).Items); !slices.Contains(labels, "Old") {
			t.Fatalf("expected Old, got %v", labels)
		}

		writeFile(t, src, "package main\n\nfunc New() {}\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(src), Type: FileChangeTypeChanged})
		client.sync(3)
		labels := labelList(client.complete(4, uri, line, char).Items)
		if !slices.Contains(labels, "New") || slices.Contains(labels, "Old") {
			t.Errorf("expected the symbols of the changed source, got %v", labels)
		}
	})

	t.Run("including scenario", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		client.initialize(1, root)
		child := file("child.yaml")
		diags := client.openDocumentAndGetDiagnostics(child, "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n")
		if len(diags.Diagnostics) != 1 {
			t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
		}

		parent := file("parent.yaml")
		writeFile(t, uriToPath(parent), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: child.yaml\n")
		client.watchedFilesChanged(FileEvent{URI: parent, Type: FileChangeTypeCreated})
		got, _ := client.sync(2)
		if p, ok := got[child]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s to be published again without diagnostics, got %v", child, got)
		}

		if err := os.Remove(uriToPath(parent)); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: parent, Type: FileChangeTypeDeleted})
		got, _ = client.sync(3)
		if p, ok := got[child]; !ok || len(p.Diagnostics) != 1 {
			t.Errorf("expected the undeclared plugin again after the deletion, got %v", got)
		}
	})
}

// TestEditorSession_RegisterWatchers checks the dynamic registration of the
// file watchers, and that the client's answer gets no reply.
func TestEditorSession_RegisterWatchers(t *testing.T) {
	for _, dynamic := range []bool{false, true} {
		client := newRunningTestClient(t)
		root, _ := newWorkspace(t)
		client.initializeWith(1, InitializeParams{
			RootURI: root,
			Capabilities: ClientCapabilities{Workspace: &WorkspaceClientCapabilities{
				DidChangeWatchedFiles: &DidChangeWatchedFilesClientCapabilities{DynamicRegistration: dynamic},
			}},
		})
		client.sendNotification("initialized", struct{}{})
		_, requests := client.sync(2)
		if !dynamic {
			if len(requests) != 0 {
				t.Errorf("without dynamic registration: unexpected requests %v", requests)
			}
			continue
		}
		if len(requests) != 1 || requests[0].Method != "client/registerCapability" {
			t.Fatalf("expected one client/registerCapability request, got %v", requests)
		}
		var params RegistrationParams
		if err := json.Unmarshal(requests[0].Params, &params); err != nil {
			t.Fatal(err)
		}
		if len(params.Registrations) != 1 || params.Registrations[0].Method != "workspace/didChangeWatchedFiles" {
			t.Fatalf("unexpected registrations %+v", params.Registrations)
		}
		opts, err := json.Marshal(params.Registrations[0].RegisterOptions)
		if err != nil {
			t.Fatal(err)
		}
		for _, pattern := range []string{"**/*.{yaml,yml}", "**/*.go", "**/*.proto", `"**/*","kind":5`} {
			if !strings.Contains(string(opts), pattern) {
				t.Errorf("watchers %s do not include %s", opts, pattern)
			}
		}

		// The client answers; the server must not answer the answer.
		client.sendRaw(`{"jsonrpc":"2.0","id":` + string(*requests[0].ID) + `,"result":null}`)
		if _, requests := client.sync(3); len(requests) != 0 {
			t.Errorf("unexpected requests after the answer: %v", requests)
		}

		// A folder change replaces the registration, so that the client
		// watches the new folders and stops watching removed ones.
		var first RegistrationParams
		_ = json.Unmarshal(requests[0].Params, &first)
		client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{
			Event: WorkspaceFoldersChangeEvent{Added: []WorkspaceFolder{{URI: pathToURI(t.TempDir()), Name: "new"}}},
		})
		_, requests = client.sync(4)
		if len(requests) != 2 || requests[0].Method != "client/unregisterCapability" || requests[1].Method != "client/registerCapability" {
			t.Fatalf("expected the registration replaced for the new folder, got %v", requests)
		}
		var unreg UnregistrationParams
		if err := json.Unmarshal(requests[0].Params, &unreg); err != nil {
			t.Fatal(err)
		}
		if len(unreg.Unregisterations) != 1 || unreg.Unregisterations[0].ID != first.Registrations[0].ID {
			t.Errorf("expected %s unregistered, got %+v", first.Registrations[0].ID, unreg)
		}
	}
}

// TestEditorSession_WorkspaceFolders checks that each document uses the
// scenarigo.yaml of the workspace folder that contains it.
func TestEditorSession_WorkspaceFolders(t *testing.T) {
	base := t.TempDir()
	folder := func(name, varName string) string {
		dir := filepath.Join(base, name)
		writeFile(t, filepath.Join(dir, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  "+varName+": 1\n")
		return pathToURI(dir)
	}
	a, b, c := folder("a", "fromA"), folder("b", "fromB"), folder("c", "fromC")

	client := newRunningTestClient(t)
	client.initializeWith(1, InitializeParams{
		RootURI:          a,
		WorkspaceFolders: []WorkspaceFolder{{URI: a, Name: "a"}, {URI: b, Name: "b"}},
	})
	text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nsteps:\n  - request:\n      url: '{{vars.$0'\n")
	complete := func(id int, root string) []string {
		t.Helper()
		uri := root + "/test.yaml"
		client.openDocument(uri, text)
		return labelList(client.complete(id, uri, line, char).Items)
	}
	if got := complete(2, a); !slices.Contains(got, "fromA") || slices.Contains(got, "fromB") {
		t.Errorf("folder a: got %v", got)
	}
	if got := complete(3, b); !slices.Contains(got, "fromB") || slices.Contains(got, "fromA") {
		t.Errorf("folder b: got %v", got)
	}

	client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{
		Event: WorkspaceFoldersChangeEvent{Added: []WorkspaceFolder{{URI: c, Name: "c"}}, Removed: []WorkspaceFolder{{URI: b, Name: "b"}}},
	})
	client.sync(4)
	if got := complete(5, c); !slices.Contains(got, "fromC") {
		t.Errorf("added folder c: got %v", got)
	}
	if got := complete(6, b); slices.Contains(got, "fromB") {
		t.Errorf("removed folder b still used: got %v", got)
	}
}

// TestEditorSession_FolderSelection checks which scenarigo.yaml documents use
// when workspace folders nest, overlap the documents or are removed.
func TestEditorSession_FolderSelection(t *testing.T) {
	scenario := "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n      target: '{{vars.host}}'\n"
	infoOn := func(diags PublishDiagnosticsParams, name string) bool {
		for _, d := range diags.Diagnostics {
			if strings.Contains(d.Message, name) {
				return true
			}
		}
		return false
	}

	t.Run("nested folders", func(t *testing.T) {
		ws := t.TempDir()
		writeFile(t, filepath.Join(ws, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  host: outer\n")
		writeFile(t, filepath.Join(ws, "main.yaml"), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: sub/child.yaml\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{
			{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(filepath.Join(ws, "sub")) + "/", Name: "sub"},
		}})
		diags := client.openDocumentAndGetDiagnostics(pathToURI(filepath.Join(ws, "sub", "child.yaml")), scenario)
		if len(diags.Diagnostics) != 0 {
			t.Errorf("the inner folder has no scenarigo.yaml and the outer folder includes the file: got %v", diagMessages(diags.Diagnostics))
		}

		// An inner scenarigo.yaml wins.
		writeFile(t, filepath.Join(ws, "sub", "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  other: 1\n")
		diags = client.openDocumentAndGetDiagnostics(pathToURI(filepath.Join(ws, "sub", "other.yaml")), "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.other}}/{{vars.host}}'\n")
		if infoOn(diags, "vars.other") || !infoOn(diags, "vars.host") {
			t.Errorf("expected the inner scenarigo.yaml, got %v", diagMessages(diags.Diagnostics))
		}
	})

	t.Run("each document is published with its folder", func(t *testing.T) {
		base := t.TempDir()
		a, b := filepath.Join(base, "a"), filepath.Join(base, "b")
		writeFile(t, filepath.Join(a, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  fromA: 1\n")
		writeFile(t, filepath.Join(b, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  fromB: 1\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(a), Name: "a"}, {URI: pathToURI(b), Name: "b"}}})
		docA, docB := pathToURI(filepath.Join(a, "s.yaml")), pathToURI(filepath.Join(b, "s.yaml"))
		client.openDocument(docA, "schemaVersion: scenario/v1\nvars:\n  x: '{{vars.fromA}}'\n")
		client.openDocument(docB, "schemaVersion: scenario/v1\nvars:\n  x: '{{vars.fromB}}'\n")

		// A watched-file event publishes every document with its own folder.
		client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Join(a, "other.yaml")), Type: FileChangeTypeCreated})
		got, _ := client.sync(2)
		for _, uri := range []string{docA, docB} {
			if p, ok := got[uri]; !ok || len(p.Diagnostics) != 0 {
				t.Errorf("%s: expected no diagnostics, got %v", uri, got[uri])
			}
		}

		// A change of a's scenarigo.yaml publishes a's documents only.
		client.sendNotification("textDocument/didOpen", DidOpenTextDocumentParams{TextDocument: TextDocumentItem{
			URI: pathToURI(filepath.Join(a, "scenarigo.yaml")), LanguageID: "yaml", Version: 1, Text: "schemaVersion: config/v1\nvars:\n  renamed: 1\n",
		}})
		got, _ = client.sync(3)
		if p, ok := got[docA]; !ok || !infoOn(p, "vars.fromA") {
			t.Errorf("expected %s again with the new scenarigo.yaml, got %v", docA, got)
		}
		if _, ok := got[docB]; ok {
			t.Errorf("%s does not use a's scenarigo.yaml but was published", docB)
		}

		// After b is removed, its document uses no folder, not a's. Without a
		// workspace no name is reported undefined, so completion tells.
		client.changeDocument(docB, 2, "schemaVersion: scenario/v1\nvars:\n  x: '{{vars.renamed}}'\n")
		client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{
			Event: WorkspaceFoldersChangeEvent{Removed: []WorkspaceFolder{{URI: pathToURI(b), Name: "b"}}},
		})
		got, _ = client.sync(4)
		if p, ok := got[docB]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s again without diagnostics, got %v", docB, p)
		}
		for _, item := range client.complete(5, docB, 2, len("  x: '{{vars.")).Items {
			if item.Label == "renamed" {
				t.Errorf("%s completes vars.renamed of a's scenarigo.yaml", docB)
			}
		}
	})

	t.Run("a removed folder is indexed again when added back", func(t *testing.T) {
		ws := t.TempDir()
		writeFile(t, filepath.Join(ws, "child.yaml"), scenario)
		client := newRunningTestClient(t)
		folder := WorkspaceFolder{URI: pathToURI(ws), Name: "ws"}
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{folder}})
		child := pathToURI(filepath.Join(ws, "child.yaml"))
		if diags := client.openDocumentAndGetDiagnostics(child, scenario); !infoOn(diags, `plugin "p"`) {
			t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
		}
		client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{Event: WorkspaceFoldersChangeEvent{Removed: []WorkspaceFolder{folder}}})
		client.sync(2)
		// Written while the folder is not part of the workspace: no event.
		writeFile(t, filepath.Join(ws, "main.yaml"), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: child.yaml\n")
		client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{Event: WorkspaceFoldersChangeEvent{Added: []WorkspaceFolder{folder}}})
		got, _ := client.sync(3)
		if p := got[child]; infoOn(p, `plugin "p"`) {
			t.Errorf("expected the includer written while the folder was away, got %v", p)
		}
	})
}

// TestEditorSession_WatchedDirectories checks events for directories and
// plugin sources given with an absolute path.
func TestEditorSession_WatchedDirectories(t *testing.T) {
	t.Run("deleted directory", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		dir := uriToPath(root)
		writeFile(t, filepath.Join(dir, "flows", "parent.yaml"), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: ../child.yaml\n")
		client.initialize(1, root)
		child := file("child.yaml")
		if diags := client.openDocumentAndGetDiagnostics(child, "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n"); len(diags.Diagnostics) != 0 {
			t.Fatalf("expected no diagnostics, got %v", diagMessages(diags.Diagnostics))
		}
		if err := os.RemoveAll(filepath.Join(dir, "flows")); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Join(dir, "flows")), Type: FileChangeTypeDeleted})
		got, _ := client.sync(2)
		if p := got[child]; len(p.Diagnostics) != 1 {
			t.Errorf("expected the undeclared plugin once flows/ is gone, got %v", p)
		}
		// The include index forgot flows/parent.yaml: renaming is not refused.
		client.changeDocument(child, 2, "schemaVersion: scenario/v1\nvars:\n  user: x\n")
		if _, respErr := client.rename(3, child, 2, 3, "account"); respErr != nil {
			t.Errorf("rename still refused after flows/ was deleted: %s", respErr.Message)
		}
	})

	t.Run("absolute plugin source", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		dir := uriToPath(root)
		src := filepath.Join(dir, "plugin")
		writeFile(t, filepath.Join(dir, "scenarigo.yaml"), "schemaVersion: config/v1\nplugins:\n  p.so:\n    src: "+src+"/\n")
		writeFile(t, filepath.Join(src, "main.go"), "package main\n\nfunc Old() {}\n")
		client.initialize(1, root)
		uri := file("test.yaml")
		text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - request:\n      client: '{{plugins.p.$0'\n")
		client.openDocument(uri, text)
		if labels := labelList(client.complete(2, uri, line, char).Items); !slices.Contains(labels, "Old") {
			t.Fatalf("expected Old, got %v", labels)
		}
		writeFile(t, filepath.Join(src, "main.go"), "package main\n\nfunc New() {}\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Join(src, "main.go")), Type: FileChangeTypeChanged})
		client.sync(3)
		if labels := labelList(client.complete(4, uri, line, char).Items); !slices.Contains(labels, "New") {
			t.Errorf("expected New, got %v", labels)
		}
	})
}

// TestEditorSession_EmptyMethod checks that a request with an empty method
// still gets an error.
func TestEditorSession_EmptyMethod(t *testing.T) {
	client := newRunningTestClient(t)
	client.sendRaw(`{"jsonrpc":"2.0","id":7,"method":""}`)
	resp := client.readError()
	if resp.Error.Code != codeMethodNotFound || string(*resp.ID) != "7" {
		t.Errorf("unexpected answer %+v", resp)
	}
}

// TestEditorSession_WatchedPaths checks that the include index follows
// directories that appear and is not rebuilt for other files that come and go.
func TestEditorSession_WatchedPaths(t *testing.T) {
	childText := "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n"
	parentText := "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: ../child.yaml\n"

	t.Run("a file that comes and goes keeps the index", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		dir := uriToPath(root)
		client.initialize(1, root)
		child := file("child.yaml")
		if diags := client.openDocumentAndGetDiagnostics(child, childText); len(diags.Diagnostics) != 1 {
			t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
		}
		// Written without an event: only a new walk of the workspace sees it.
		writeFile(t, filepath.Join(dir, "flows", "parent.yaml"), parentText)
		probe := pathToURI(filepath.Join(dir, "4913")) // nvim's write test file
		client.watchedFilesChanged(FileEvent{URI: probe, Type: FileChangeTypeCreated}, FileEvent{URI: probe, Type: FileChangeTypeDeleted})
		got, _ := client.sync(2)
		if p := got[child]; len(p.Diagnostics) != 1 {
			t.Errorf("the workspace was walked again for a file that came and went: got %v", p)
		}
	})

	t.Run("a directory that appears is indexed", func(t *testing.T) {
		client := newRunningTestClient(t)
		root, file := newWorkspace(t)
		dir := uriToPath(root)
		client.initialize(1, root)
		child := file("child.yaml")
		if diags := client.openDocumentAndGetDiagnostics(child, childText); len(diags.Diagnostics) != 1 {
			t.Fatalf("expected the undeclared plugin, got %v", diagMessages(diags.Diagnostics))
		}
		writeFile(t, filepath.Join(dir, "flows", "parent.yaml"), parentText)
		client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Join(dir, "flows")), Type: FileChangeTypeCreated})
		got, _ := client.sync(2)
		if p := got[child]; len(p.Diagnostics) != 0 {
			t.Errorf("expected the scenario of the new directory to include the file, got %v", p)
		}
	})
}

// TestEditorSession_WatchedFileEdges checks the watched-file events and
// folders whose handling could leave a rename or the diagnostics with the
// wrong includes or the wrong scenarigo.yaml.
func TestEditorSession_WatchedFileEdges(t *testing.T) {
	child := "schemaVersion: scenario/v1\nvars:\n  user: 1\nsteps:\n  - protocol: grpc\n    request:\n      client: '{{plugins.p.Client}}'\n      method: '{{vars.user}}'\n"
	open := func(client *testClient, id int, uri, text string) map[string]PublishDiagnosticsParams {
		t.Helper()
		client.sendNotification("textDocument/didOpen", DidOpenTextDocumentParams{TextDocument: TextDocumentItem{URI: uri, LanguageID: "yaml", Version: 1, Text: text}})
		got, _ := client.sync(id)
		return got
	}
	renameError := func(client *testClient, id int, uri string) string {
		t.Helper()
		_, err := client.rename(id, uri, 2, 2, "account")
		if err == nil {
			return ""
		}
		return err.Message
	}

	t.Run("an includer on disk that cannot be read", func(t *testing.T) {
		root, file := newWorkspace(t)
		parent := uriToPath(file("parent.yaml"))
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		if msg := renameError(client, 3, file("child.yaml")); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Fatalf("expected the includer to refuse the rename, got %q", msg)
		}

		// A merge conflict: the file still includes the scenario.
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n<<<<<<< HEAD\n  - include: child.yaml\n=======\n  - include: other.yaml\n>>>>>>> theirs\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeChanged})
		client.sync(4)
		if msg := renameError(client, 5, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Errorf("expected an unreadable includer to refuse the rename, got %q", msg)
		}

		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: other.yaml\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeChanged})
		client.sync(6)
		if msg := renameError(client, 7, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the includer reads again, got %q", msg)
		}
	})

	t.Run("an includer closed over a file that cannot be read", func(t *testing.T) {
		root, file := newWorkspace(t)
		parent := file("parent.yaml")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		open(client, 3, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		writeFile(t, uriToPath(parent), "schemaVersion: scenario/v1\nsteps: [\n  - include: child.yaml\n")
		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: parent}})
		client.sync(4)
		if msg := renameError(client, 5, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Errorf("expected an unreadable includer to refuse the rename, got %q", msg)
		}
	})

	t.Run("ytt enabled in an outer folder", func(t *testing.T) {
		a := t.TempDir()
		b := filepath.Join(a, "b")
		writeFile(t, filepath.Join(a, "scenarigo.yaml"), "schemaVersion: config/v1\ninput:\n  yaml:\n    ytt:\n      enabled: true\n")
		writeFile(t, filepath.Join(b, "scenarigo.yaml"), "schemaVersion: config/v1\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(a), Name: "a"}, {URI: pathToURI(b), Name: "b"}}})
		uri := pathToURI(filepath.Join(b, "s.yaml"))
		open(client, 2, uri, child)
		if msg := renameError(client, 3, uri); !strings.Contains(msg, "enables ytt") {
			t.Errorf("expected the ytt of the outer folder to refuse the rename, got %q", msg)
		}
	})

	t.Run("an inner scenarigo.yaml open and never saved", func(t *testing.T) {
		ws := t.TempDir()
		sub := filepath.Join(ws, "sub")
		writeFile(t, filepath.Join(ws, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  host: outer\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(sub), Name: "sub"}}})
		scenario := pathToURI(filepath.Join(sub, "s.yaml"))
		got := open(client, 2, scenario, "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.inner}}'\n")
		if len(got[scenario].Diagnostics) != 1 {
			t.Fatalf("expected the undefined vars.inner, got %v", got)
		}

		config := pathToURI(filepath.Join(sub, "scenarigo.yaml"))
		got = open(client, 3, config, "schemaVersion: config/v1\nvars:\n  inner: 1\n  copy: '{{vars.inner}}'\n")
		if p := got[config]; len(p.Diagnostics) != 0 {
			t.Errorf("expected the open scenarigo.yaml to be checked with itself, got %v", diagMessages(p.Diagnostics))
		}
		if p, ok := got[scenario]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s again with the open scenarigo.yaml, got %v", scenario, got)
		}

		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: config}})
		got, _ = client.sync(4)
		if p, ok := got[scenario]; !ok || len(p.Diagnostics) != 1 {
			t.Errorf("expected %s again without the closed scenarigo.yaml, got %v", scenario, got)
		}
	})

	t.Run("a deleted directory named like a YAML file", func(t *testing.T) {
		root, file := newWorkspace(t)
		dir := uriToPath(file("flows.yaml"))
		writeFile(t, filepath.Join(dir, "parent.yaml"), "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: ../child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		got := open(client, 2, file("child.yaml"), child)
		if p := got[file("child.yaml")]; len(p.Diagnostics) != 0 {
			t.Fatalf("expected the includer to declare the plugin, got %v", diagMessages(p.Diagnostics))
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: pathToURI(dir), Type: FileChangeTypeDeleted})
		got, _ = client.sync(3)
		if p := got[file("child.yaml")]; len(p.Diagnostics) != 1 {
			t.Errorf("expected the undeclared plugin once the directory is gone, got %v", p)
		}
	})

	t.Run("directories the walk skips", func(t *testing.T) {
		root, file := newWorkspace(t)
		client := newRunningTestClient(t)
		client.initialize(1, root)
		got := open(client, 2, file("child.yaml"), child)
		if p := got[file("child.yaml")]; len(p.Diagnostics) != 1 {
			t.Fatalf("expected the undeclared plugin, got %v", diagMessages(p.Diagnostics))
		}
		includer := "schemaVersion: scenario/v1\nplugins:\n  p: p.so\nsteps:\n  - include: ../../child.yaml\n"
		for i, dir := range []string{"node_modules", "vendor", ".hidden"} {
			path := filepath.Join(uriToPath(root), dir, "pkg", "parent.yaml")
			writeFile(t, path, includer)
			client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Dir(filepath.Dir(path))), Type: FileChangeTypeCreated}, FileEvent{URI: pathToURI(path), Type: FileChangeTypeChanged})
			got, _ = client.sync(3 + i)
			if p := got[file("child.yaml")]; len(p.Diagnostics) != 1 {
				t.Errorf("%s: expected a scenario there not to be seen, got %v", dir, p)
			}
		}
	})

	t.Run("an included scenario published with its own folder", func(t *testing.T) {
		ws := t.TempDir()
		sub := filepath.Join(ws, "sub")
		writeFile(t, filepath.Join(ws, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  host: outer\n")
		writeFile(t, filepath.Join(sub, "scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  other: 1\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(sub), Name: "sub"}}})
		included := pathToURI(filepath.Join(sub, "child.yaml"))
		open(client, 2, included, "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.other}}'\n")
		got := open(client, 3, pathToURI(filepath.Join(ws, "main.yaml")), "schemaVersion: scenario/v1\nsteps:\n  - include: sub/child.yaml\n")
		if p, ok := got[included]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s again with the scenarigo.yaml of its folder, got %v", included, got)
		}
	})

	t.Run("an open includer that does not parse", func(t *testing.T) {
		root, file := newWorkspace(t)
		parent := file("parent.yaml")
		writeFile(t, uriToPath(parent), "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		open(client, 3, parent, "schemaVersion: scenario/v1\nsteps:\n<<<<<<< HEAD\n  - include: child.yaml\n=======\n  - include: other.yaml\n>>>>>>> theirs\n")
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Errorf("expected an includer open with a conflict to refuse the rename, got %q", msg)
		}

		change := func(id, version int, text string) {
			t.Helper()
			client.sendNotification("textDocument/didChange", DidChangeTextDocumentParams{
				TextDocument:   VersionedTextDocumentIdentifier{TextDocumentIdentifier: TextDocumentIdentifier{URI: parent}, Version: version},
				ContentChanges: []TextDocumentContentChangeEvent{{Text: text}},
			})
			client.sync(id)
		}
		change(5, 2, "schemaVersion: scenario/v1\nsteps:\n  - include: other.yaml\n")
		if msg := renameError(client, 6, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the includer parses without the include, got %q", msg)
		}
		// The last parse of the buffer does not include the scenario; its text may.
		change(7, 3, "schemaVersion: scenario/v1\nsteps: [\n  - include: child.yaml\n")
		if msg := renameError(client, 8, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Errorf("expected an includer edited into text that does not parse to refuse the rename, got %q", msg)
		}
	})

	t.Run("an includer that never was on disk", func(t *testing.T) {
		root, file := newWorkspace(t)
		parent := file("parent.yaml")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		open(client, 3, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Fatalf("expected the open includer to refuse the rename, got %q", msg)
		}
		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: parent}})
		client.sync(5)
		if msg := renameError(client, 6, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the includer is gone, got %q", msg)
		}
	})

	t.Run("a deleted directory that held an unreadable includer", func(t *testing.T) {
		root, file := newWorkspace(t)
		dir := uriToPath(file("flows"))
		parent := filepath.Join(dir, "parent.yaml")
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: ../child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps: [\n  - include: ../child.yaml\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeChanged})
		client.sync(3)
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Fatalf("expected the unreadable includer to refuse the rename, got %q", msg)
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: pathToURI(dir), Type: FileChangeTypeDeleted})
		client.sync(5)
		if msg := renameError(client, 6, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the directory is gone, got %q", msg)
		}
	})

	t.Run("a workspace folder with a name the walk skips", func(t *testing.T) {
		ws := t.TempDir()
		for _, name := range []string{"vendor", ".e2e"} {
			inner := filepath.Join(ws, name)
			writeFile(t, filepath.Join(inner, "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
			client := newRunningTestClient(t)
			client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(inner), Name: name}}})
			uri := pathToURI(filepath.Join(inner, "child.yaml"))
			open(client, 2, uri, child)
			if msg := renameError(client, 3, uri); !strings.Contains(msg, "parent.yaml includes this scenario") {
				t.Errorf("%s: expected the includer in the folder to refuse the rename, got %q", name, msg)
			}
		}
	})

	t.Run("a directory the walk skips that holds a workspace folder", func(t *testing.T) {
		ws := t.TempDir()
		inner := filepath.Join(ws, "vendor", "x")
		// As for a workspace of the outer folder alone, the scenarios of the
		// vendor directory itself are not searched.
		writeFile(t, filepath.Join(ws, "vendor", "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: x/child.yaml\n")
		writeFile(t, filepath.Join(inner, "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(inner), Name: "x"}}})
		uri := pathToURI(filepath.Join(inner, "child.yaml"))
		open(client, 2, uri, child)
		msg := renameError(client, 3, uri)
		if msg != "cannot rename vars.user: parent.yaml includes this scenario and can refer to its vars" {
			t.Errorf("expected only the includer in the folder to refuse the rename, got %q", msg)
		}
	})

	t.Run("a file that does not parse closed in a directory the walk skips", func(t *testing.T) {
		root, file := newWorkspace(t)
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		helm := file(".helm/templates/cm.yaml")
		text := "data: {{- include \"x\" . }}\n  a: [\n"
		writeFile(t, uriToPath(helm), text)
		open(client, 3, helm, text)
		if msg := renameError(client, 30, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename while the file is open, got %q", msg)
		}
		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: helm}})
		client.sync(4)
		if msg := renameError(client, 5, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the file is closed, got %q", msg)
		}
	})

	t.Run("a YAML file under a directory that cannot be searched", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs a directory permission that the user cannot bypass")
		}
		root, file := newWorkspace(t)
		dir := uriToPath(file("flows"))
		parent := filepath.Join(dir, "parent.yaml")
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: ../child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeChanged})
		client.sync(3)
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "could not be fully searched") {
			t.Errorf("expected an includer that cannot be looked at to refuse the rename, got %q", msg)
		}
	})

	t.Run("a document outside the root with a scenarigo.yaml open", func(t *testing.T) {
		root, file := newWorkspace(t)
		client := newRunningTestClient(t)
		client.initialize(1, root)
		outside := pathToURI(filepath.Join(t.TempDir(), "s.yaml"))
		got := open(client, 2, outside, "schemaVersion: scenario/v1\nvars:\n  a: '{{vars.inner}}'\n")
		if len(got[outside].Diagnostics) != 1 {
			t.Fatalf("expected the undefined vars.inner, got %v", got)
		}
		got = open(client, 3, file("scenarigo.yaml"), "schemaVersion: config/v1\nvars:\n  inner: 1\n")
		if p, ok := got[outside]; !ok || len(p.Diagnostics) != 0 {
			t.Errorf("expected %s again with the scenarigo.yaml of the root, got %v", outside, got)
		}
	})

	t.Run("a skipped directory that holds a workspace folder moved away and back", func(t *testing.T) {
		ws := t.TempDir()
		vendor := filepath.Join(ws, "vendor")
		inner := filepath.Join(vendor, "x")
		writeFile(t, filepath.Join(inner, "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(inner), Name: "x"}}})
		uri := pathToURI(filepath.Join(inner, "child.yaml"))
		open(client, 2, uri, child)
		moved := filepath.Join(ws, "vendor.bak")
		for i, step := range [][2]string{{vendor, moved}, {moved, vendor}} {
			if err := os.Rename(step[0], step[1]); err != nil {
				t.Fatal(err)
			}
			client.watchedFilesChanged(FileEvent{URI: pathToURI(step[0]), Type: FileChangeTypeDeleted}, FileEvent{URI: pathToURI(step[1]), Type: FileChangeTypeCreated})
			client.sync(3 + i)
		}
		if msg := renameError(client, 5, uri); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Errorf("expected the includer in the folder to refuse the rename again, got %q", msg)
		}
	})

	t.Run("a workspace folder added in a directory the walk skips", func(t *testing.T) {
		ws := t.TempDir()
		inner := filepath.Join(ws, ".x", "y")
		writeFile(t, filepath.Join(inner, "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: ../../child.yaml\n")
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}}})
		uri := pathToURI(filepath.Join(ws, "child.yaml"))
		open(client, 2, uri, child)
		if msg := renameError(client, 3, uri); msg != "" {
			t.Fatalf("expected the rename without includers, got %q", msg)
		}
		client.sendNotification("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{Event: WorkspaceFoldersChangeEvent{Added: []WorkspaceFolder{{URI: pathToURI(inner), Name: "y"}}}})
		client.sync(4)
		if msg := renameError(client, 5, uri); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Errorf("expected the includer in the added folder to refuse the rename, got %q", msg)
		}
	})

	t.Run("events and buffers in a workspace folder with a name the walk skips", func(t *testing.T) {
		ws := t.TempDir()
		vendor := filepath.Join(ws, "vendor")
		writeFile(t, filepath.Join(vendor, "child.yaml"), child)
		client := newRunningTestClient(t)
		client.initializeWith(1, InitializeParams{WorkspaceFolders: []WorkspaceFolder{{URI: pathToURI(ws), Name: "ws"}, {URI: pathToURI(vendor), Name: "vendor"}}})
		uri := pathToURI(filepath.Join(vendor, "child.yaml"))
		open(client, 2, uri, child)
		if msg := renameError(client, 3, uri); msg != "" {
			t.Fatalf("expected the rename without includers, got %q", msg)
		}
		includer := "schemaVersion: scenario/v1\nsteps:\n  - include: ../child.yaml\n"

		parent := filepath.Join(vendor, "parent.yaml")
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: child.yaml\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeChanged})
		client.sync(4)
		if msg := renameError(client, 5, uri); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Errorf("changed file: expected the includer to refuse the rename, got %q", msg)
		}
		if err := os.Remove(parent); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeDeleted})
		client.sync(6)

		flows := filepath.Join(vendor, "flows")
		writeFile(t, filepath.Join(flows, "flow.yaml"), includer)
		client.watchedFilesChanged(FileEvent{URI: pathToURI(flows), Type: FileChangeTypeCreated})
		client.sync(7)
		if msg := renameError(client, 8, uri); !strings.Contains(msg, "flow.yaml includes this scenario") {
			t.Errorf("created directory: expected the includer to refuse the rename, got %q", msg)
		}
		if err := os.RemoveAll(flows); err != nil {
			t.Fatal(err)
		}
		client.watchedFilesChanged(FileEvent{URI: pathToURI(flows), Type: FileChangeTypeDeleted})
		client.sync(9)

		closed := pathToURI(filepath.Join(vendor, "flows2", "closed.yaml"))
		writeFile(t, uriToPath(closed), includer)
		open(client, 10, closed, includer)
		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: closed}})
		client.sync(11)
		if msg := renameError(client, 12, uri); !strings.Contains(msg, "closed.yaml includes this scenario") {
			t.Errorf("closed buffer: expected the includer on disk to refuse the rename, got %q", msg)
		}
	})

	t.Run("an open buffer that does not parse and mentions no include", func(t *testing.T) {
		root, file := newWorkspace(t)
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		open(client, 3, file("other.yaml"), "schemaVersion: scenario/v1\nsteps: [\n")
		if msg := renameError(client, 4, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename, got %q", msg)
		}
	})

	t.Run("an includer closed in a directory the walk skips", func(t *testing.T) {
		root, file := newWorkspace(t)
		parent := file("node_modules/pkg/parent.yaml")
		text := "schemaVersion: scenario/v1\nsteps:\n  - include: ../../child.yaml\n"
		writeFile(t, uriToPath(parent), text)
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		open(client, 3, parent, text)
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Fatalf("expected the open includer to refuse the rename, got %q", msg)
		}
		client.sendNotification("textDocument/didClose", DidCloseTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: parent}})
		client.sync(5)
		if msg := renameError(client, 6, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the includer is closed, as the walk leaves it out, got %q", msg)
		}
	})

	t.Run("a directory under a directory that cannot be searched", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs a directory permission that the user cannot bypass")
		}
		root, file := newWorkspace(t)
		a := uriToPath(file("a"))
		writeFile(t, filepath.Join(a, "flows", "parent.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - include: ../../child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		if err := os.Chmod(a, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(a, 0o755) })
		client.watchedFilesChanged(FileEvent{URI: pathToURI(filepath.Join(a, "flows")), Type: FileChangeTypeDeleted})
		client.sync(3)
		if msg := renameError(client, 4, file("child.yaml")); !strings.Contains(msg, "parent.yaml includes this scenario") {
			t.Errorf("expected what the index held there to stay, got %q", msg)
		}
	})

	t.Run("a directory replaced by a file", func(t *testing.T) {
		root, file := newWorkspace(t)
		flows := uriToPath(file("flows"))
		parent := filepath.Join(flows, "parent.yaml")
		writeFile(t, parent, "schemaVersion: scenario/v1\nsteps:\n  - include: ../child.yaml\n")
		client := newRunningTestClient(t)
		client.initialize(1, root)
		open(client, 2, file("child.yaml"), child)
		if err := os.RemoveAll(flows); err != nil {
			t.Fatal(err)
		}
		writeFile(t, flows, "not a directory\n")
		client.watchedFilesChanged(FileEvent{URI: pathToURI(parent), Type: FileChangeTypeDeleted}, FileEvent{URI: pathToURI(flows), Type: FileChangeTypeCreated})
		client.sync(3)
		if msg := renameError(client, 4, file("child.yaml")); msg != "" {
			t.Errorf("expected the rename once the includer is gone, got %q", msg)
		}
	})
}

// TestEditorSession_GRPCProtoExample checks examples/grpc/scenarios/proto.yaml:
// the steps whose options list proto files complete services, methods and
// message fields, and the first step, which uses reflection, gets nothing
// from the proto files.
func TestEditorSession_GRPCProtoExample(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "grpc"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "scenarios", "proto.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	// at returns the position after "key: " on the n-th (0-based) line with the key.
	at := func(key string, n int) (int, int) {
		t.Helper()
		for i, l := range lines {
			if strings.HasPrefix(strings.TrimSpace(l), key+":") {
				if n == 0 {
					return i, strings.Index(l, key+":") + len(key) + 2
				}
				n--
			}
		}
		t.Fatalf("no %s line", key)
		return 0, 0
	}

	client := newRunningTestClient(t)
	client.initialize(1, pathToURI(dir))
	uri := pathToURI(path)
	diags := client.openDocumentAndGetDiagnostics(uri, text)
	for _, d := range diags.Diagnostics {
		if d.Severity == DiagnosticSeverityError || d.Severity == DiagnosticSeverityWarning {
			t.Errorf("line %d: %s", d.Range.Start.Line+1, d.Message)
		}
	}

	const ping = "scenarigo.examples.grpc.service.Ping"
	line, char := at("service", 0)
	if labels := labelList(client.complete(2, uri, line, char).Items); slices.Contains(labels, ping) {
		t.Errorf("step 1 uses reflection, but got services %v", labels)
	}
	line, char = at("service", 1)
	if labels := labelList(client.complete(3, uri, line, char).Items); !slices.Contains(labels, ping) {
		t.Errorf("step 2: expected %s, got %v", ping, labels)
	}
	line, char = at("method", 1)
	if labels := labelList(client.complete(4, uri, line, char).Items); !slices.Contains(labels, "Ping") {
		t.Errorf("step 2: expected the Ping method, got %v", labels)
	}
	line, _ = at("messageId", 0)
	char = strings.Index(lines[line], "messageId")
	// messageBody is set on the next line.
	if labels := labelList(client.complete(5, uri, line, char).Items); !slices.Contains(labels, "messageId") || slices.Contains(labels, "messageBody") {
		t.Errorf("step 3: expected the EchoRequest fields that are not set, got %v", labels)
	}
}

// TestEditorSession_GRPCProtoChanged checks that the compiled proto files are
// forgotten when an imported proto file changes on disk.
func TestEditorSession_GRPCProtoChanged(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	dir := uriToPath(root)
	writeFile(t, filepath.Join(dir, "proto", "svc.proto"), "syntax = \"proto3\";\npackage p;\nimport \"common.proto\";\nservice S { rpc M(common.Req) returns (common.Req); }\n")
	common := filepath.Join(dir, "proto", "common.proto")
	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req { string before = 1; }\n")
	client.initialize(1, root)

	uri := file("test.yaml")
	text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: [proto]\n          files: [svc.proto]\n      service: p.S\n      method: M\n      message:\n        $0\n")
	client.openDocument(uri, text)
	if labels := labelList(client.complete(2, uri, line, char).Items); !slices.Contains(labels, "before") {
		t.Fatalf("expected before, got %v", labels)
	}

	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req { string after = 1; }\n")
	client.watchedFilesChanged(FileEvent{URI: pathToURI(common), Type: FileChangeTypeChanged})
	client.sync(3)
	if labels := labelList(client.complete(4, uri, line, char).Items); !slices.Contains(labels, "after") {
		t.Errorf("expected the field of the changed import, got %v", labels)
	}
}

func TestEditorSession_GRPCProtoOutsideWorkspace(t *testing.T) {
	client := newRunningTestClient(t)
	base := t.TempDir()
	ws := filepath.Join(base, "ws")
	common := filepath.Join(base, "shared", "common.proto")
	writeFile(t, filepath.Join(base, "shared", "svc.proto"), "syntax = \"proto3\";\npackage p;\nimport \"common.proto\";\nservice S { rpc M(common.Req) returns (common.Req); }\n")
	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req { string before = 1; }\n")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	client.initialize(1, pathToURI(ws))

	uri := pathToURI(filepath.Join(ws, "test.yaml"))
	text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: [../shared]\n          files: [svc.proto]\n      service: p.S\n      method: M\n      message:\n        $0\n")
	client.openDocument(uri, text)
	if labels := labelList(client.complete(2, uri, line, char).Items); !slices.Contains(labels, "before") {
		t.Fatalf("expected before, got %v", labels)
	}

	// No watcher covers the import outside the workspace folder.
	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req { string after = 1; }\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(common, later, later); err != nil {
		t.Fatal(err)
	}
	if labels := labelList(client.complete(3, uri, line, char).Items); !slices.Contains(labels, "after") {
		t.Errorf("expected the field of the changed import, got %v", labels)
	}
}

func TestEditorSession_GRPCProtoDirectoryMoved(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	dir := uriToPath(root)
	writeFile(t, filepath.Join(dir, "proto", "svc.proto"), "syntax = \"proto3\";\npackage p;\nimport \"common/common.proto\";\nservice S { rpc M(common.Req) returns (common.Req); }\n")
	writeFile(t, filepath.Join(dir, "proto", "common", "common.proto"), "syntax = \"proto3\";\npackage common;\nmessage Req { string before = 1; }\n")
	client.initialize(1, root)

	uri := file("test.yaml")
	text, line, char, _ := parseCursorMarker("schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: [proto]\n          files: [svc.proto]\n      service: p.S\n      method: M\n      message:\n        $0\n")
	client.openDocument(uri, text)
	if labels := labelList(client.complete(2, uri, line, char).Items); !slices.Contains(labels, "before") {
		t.Fatalf("expected before, got %v", labels)
	}

	from, to := filepath.Join(dir, "proto", "common"), filepath.Join(dir, "proto", "old")
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	client.watchedFilesChanged(
		FileEvent{URI: pathToURI(from), Type: FileChangeTypeDeleted},
		FileEvent{URI: pathToURI(to), Type: FileChangeTypeCreated},
	)
	client.sync(3)
	if labels := labelList(client.complete(4, uri, line, char).Items); slices.Contains(labels, "before") {
		t.Errorf("the import is gone, but its field is still offered: %v", labels)
	}
}

// TestEditorSession_GRPCProtoKeyBeingTyped completes a key typed on a line of
// its own: until its colon the document does not parse as YAML, and the
// edit must still replace what was typed.
func TestEditorSession_GRPCProtoKeyBeingTyped(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	writeFile(t, filepath.Join(uriToPath(root), "proto", "svc.proto"), "syntax = \"proto3\";\npackage p;\nservice S { rpc M(Req) returns (Req); }\nmessage Req { string user_name = 1; string email = 2; }\n")
	client.initialize(1, root)

	uri := file("test.yaml")
	head := "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: [proto]\n          files: [svc.proto]\n      service: p.S\n      method: M\n      message:\n        userName: x\n"
	client.openDocument(uri, head+"        \n")
	client.changeDocument(uri, 2, head+"        em\n")
	list := client.complete(2, uri, 12, 10)
	i := slices.IndexFunc(list.Items, func(item CompletionItem) bool { return item.Label == "email" })
	if i < 0 || slices.ContainsFunc(list.Items, func(item CompletionItem) bool { return item.Label == "userName" }) {
		t.Fatalf("expected email and not userName, got %v", labelList(list.Items))
	}
	if edit := list.Items[i].TextEdit; edit == nil || edit.Range.Start.Character != 8 || edit.Range.End.Character != 10 || edit.NewText != "email: " {
		t.Errorf("email edits %+v, want 12:8-10 with \"email: \"", edit)
	}
}

// TestEditorSession_RunLensReadsScenarigoYAMLFromDisk checks that the Run
// lens follows input.excludes of scenarigo.yaml on disk, not of its unsaved
// buffer: the clients save the scenario before they run it, and scenarigo
// reads scenarigo.yaml from disk.
func TestEditorSession_RunLensReadsScenarigoYAMLFromDisk(t *testing.T) {
	scenario := "schemaVersion: scenario/v1\nsteps: []\n"
	excluding := "schemaVersion: config/v1\ninput:\n  excludes: ['a\\.yaml$']\n"
	plain := "schemaVersion: config/v1\n"
	for _, tc := range []struct {
		name, disk, buffer, bufferPath, scenarioPath string
		want                                         int
	}{
		{name: "the buffer drops the exclude", disk: excluding, buffer: plain, want: 0},
		{name: "the buffer adds the exclude", disk: plain, buffer: excluding, want: 1},
		{name: "a buffer not on disk is not a directory to run from", disk: excluding, buffer: plain, bufferPath: "sub/scenarigo.yaml", scenarioPath: "sub/a.yaml", want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newRunningTestClient(t)
			root, file := newWorkspace(t)
			if err := os.WriteFile(uriToPath(file("scenarigo.yaml")), []byte(tc.disk), 0o600); err != nil {
				t.Fatal(err)
			}
			client.initialize(1, root)
			client.openDocument(file(cmp.Or(tc.bufferPath, "scenarigo.yaml")), tc.buffer)
			uri := file(cmp.Or(tc.scenarioPath, "a.yaml"))
			client.openDocument(uri, scenario)
			client.sendRequest(2, "textDocument/codeLens", CodeLensParams{TextDocument: TextDocumentIdentifier{URI: uri}})
			var lenses []CodeLens
			if err := json.Unmarshal(client.readResponse(), &lenses); err != nil {
				t.Fatal(err)
			}
			if len(lenses) != tc.want {
				t.Errorf("got %d lenses, want %d", len(lenses), tc.want)
			}
		})
	}
}
