package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCompileProtosRetriesFailures(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "svc.proto"), "syntax = \"proto3\";\npackage p;\nimport \"common.proto\";\nservice S { rpc M(common.Req) returns (common.Req); }\n")
	common := filepath.Join(dir, "common.proto")
	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req {\n")

	s := NewServer()
	s.logger = log.New(io.Discard, "", 0)
	imports, files := []string{dir}, []string{"svc.proto"}
	if fds := s.compileProtos(imports, files); fds != nil {
		t.Fatal("a broken import compiled")
	}

	// The fixed import is not one of the listed files: the failure stays
	// cached until it is tried again.
	writeFile(t, common, "syntax = \"proto3\";\npackage common;\nmessage Req { string a = 1; }\n")
	if fds := s.compileProtos(imports, files); fds != nil {
		t.Fatal("a failed compilation was tried again at once")
	}
	s.protoCache[protoCacheKey(imports, files)].retryAt = time.Now().Add(-time.Second)
	if fds := s.compileProtos(imports, files); fds == nil {
		t.Fatal("a failed compilation was not tried again")
	}
}

func TestProtoRetryDelay(t *testing.T) {
	timeout := protoRetryDelay(context.DeadlineExceeded)
	failure := protoRetryDelay(errors.New("syntax error"))
	if timeout <= failure {
		t.Errorf("a timeout is tried again after %v, a failure after %v", timeout, failure)
	}
}

func TestSiblingKeysOutOfRange(t *testing.T) {
	lines := []string{"message:", "  a: 1"}
	if keys := siblingKeys(lines, 5, keySlot{}); keys != nil {
		t.Errorf("keys = %v", keys)
	}
}

// TestProtoAliasBomb opens a small file whose aliases expand to a million
// import paths: the server must refuse to expand it rather than block.
func TestProtoAliasBomb(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nvars:\n  l0: &l0 x.proto\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "  l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", i-1), 10), ", "))
	}
	b.WriteString("steps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: *l6\n          files: [svc.proto]\n      service: t.S\n")
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	client.initialize(1, root)
	start := time.Now()
	client.openDocumentAndGetDiagnostics(file("test.yaml"), b.String())
	if d := time.Since(start); !raceEnabled && d > time.Second {
		t.Errorf("diagnostics took %v", d)
	}
}

// protoSession opens a scenario in a workspace with a proto file and
// returns its diagnostics and how long they took.
func protoSession(t *testing.T, text string) ([]string, time.Duration) {
	t.Helper()
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	writeFile(t, filepath.Join(uriToPath(root), "proto", "a.proto"), "syntax = \"proto3\";\npackage a;\nservice A { rpc M(R) returns (R); }\nmessage R { string x = 1; }\n")
	writeFile(t, filepath.Join(uriToPath(root), "proto", "b.proto"), "syntax = \"proto3\";\npackage b;\nservice B { rpc M(R) returns (R); }\nmessage R { string y = 1; }\n")
	client.initialize(1, root)
	start := time.Now()
	diags := client.openDocumentAndGetDiagnostics(file("test.yaml"), text)
	return diagMessages(diags.Diagnostics), time.Since(start)
}

// TestProtoAliasBombWithRedefinedAnchors redefines the anchors of an alias
// bomb after their use: an alias takes the last anchor of its name in its
// document, as the size guard does.
func TestProtoAliasBombWithRedefinedAnchors(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nvars:\n  l0: &l0 x.proto\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "  l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", i-1), 10), ", "))
	}
	b.WriteString("steps:\n  - protocol: grpc\n    request:\n      options:\n        proto:\n          imports: *l6\n          files: [a.proto]\n      service: a.A\nanchors:\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "  r%d: &l%d x\n", i, i)
	}
	if _, d := protoSession(t, b.String()); !raceEnabled && d > time.Second {
		t.Errorf("diagnostics took %v", d)
	}
}

// TestProtoLargeDocument checks the last step of a scenario with 2,000
// gRPC steps.
func TestProtoLargeDocument(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nsteps:\n")
	for i := range 2000 {
		fmt.Fprintf(&b, "  - title: step %d\n    protocol: grpc\n    request:\n      options: {proto: {imports: [proto], files: [a.proto]}}\n      service: a.A\n      method: M\n      metadata: {k: v}\n      message: {x: a, bogus%d: 1}\n    expect:\n      code: OK\n      message: {x: a}\n", i, i)
	}
	messages, _ := protoSession(t, b.String())
	if !slices.Contains(messages, `unknown field "bogus1999" in a.R`) {
		t.Errorf("no warning on the last step (%d diagnostics)", len(messages))
	}
}

// TestProtoManyDocuments checks that the proto diagnostics of a file of many
// documents of one step each scale linearly: steps are found without
// scanning every document for each of them.
func TestProtoManyDocuments(t *testing.T) {
	root, file := newWorkspace(t)
	writeFile(t, filepath.Join(uriToPath(root), "proto", "a.proto"), "syntax = \"proto3\";\npackage a;\nservice A { rpc M(R) returns (R); }\nmessage R { string x = 1; }\n")
	text := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "---\nschemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options: {proto: {imports: [proto], files: [a.proto]}}\n      service: a.A\n      method: M\n      message: {bogus%d: 1}\n", i)
		}
		return b.String()
	}
	s := NewServer()
	s.logger = log.New(io.Discard, "", 0)
	s.rootURI = root
	open := func(n int) *document {
		s.docs.Open(file("test.yaml"), 1, text(n))
		return s.docs.Get(file("test.yaml"))
	}
	if messages := diagMessages(s.protoDiagnostics(open(2000))); !slices.Contains(messages, `unknown field "bogus1999" in a.R`) {
		t.Errorf("no warning on the last document (%d diagnostics)", len(messages))
	}
	assertLinear(t, 500, func(n int) time.Duration {
		doc := open(n)
		start := time.Now()
		s.protoDiagnostics(doc)
		return time.Since(start)
	})
}

// TestProtoAliases checks aliases as scenarigo resolves them, also to an
// anchor in an earlier document, and an alias being typed elsewhere does not
// matter.
func TestProtoAliases(t *testing.T) {
	text := `schemaVersion: scenario/v1
anchors:
  opts: &opts {proto: {imports: [proto], files: [a.proto]}}
  svc: &svc a.A
  host: &host localhost:8080
steps:
  - protocol: grpc
    request: {target: *host, options: *opts, service: *svc, method: M, message: {bogus1: 1}}
  - protocol: http
    request: {url: *bas}
---
schemaVersion: scenario/v1
anchors:
  opts: &opts {proto: {imports: [proto], files: [b.proto]}}
  svc: &svc b.B
steps:
  - protocol: grpc
    request: {target: *host, options: *opts, service: *svc, method: M, message: {bogus2: 1}}
`
	messages, _ := protoSession(t, text)
	for _, want := range []string{`unknown field "bogus1" in a.R`, `unknown field "bogus2" in b.R`} {
		if !slices.Contains(messages, want) {
			t.Errorf("no %s in %v", want, messages)
		}
	}
	for _, m := range messages {
		if strings.Contains(m, "unknown gRPC service") {
			t.Errorf("unexpected %s", m)
		}
	}
}

// TestProtoNullOptions: null options are no options, and those of
// scenarigo.yaml apply.
func TestProtoNullOptions(t *testing.T) {
	client := newRunningTestClient(t)
	root, file := newWorkspace(t)
	dir := uriToPath(root)
	writeFile(t, filepath.Join(dir, "proto", "a.proto"), "syntax = \"proto3\";\npackage a;\nservice A { rpc M(R) returns (R); }\nmessage R { string x = 1; }\n")
	writeFile(t, filepath.Join(dir, "scenarigo.yaml"), "schemaVersion: config/v1\nprotocols:\n  grpc:\n    request:\n      proto: {imports: [proto], files: [a.proto]}\n")
	client.initialize(1, root)
	diags := client.openDocumentAndGetDiagnostics(file("test.yaml"), "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options:\n        # proto: {files: [b.proto]}\n      service: a.A\n      method: M\n      message: {bogus: 1}\n")
	if messages := diagMessages(diags.Diagnostics); !slices.Contains(messages, `unknown field "bogus" in a.R`) {
		t.Errorf("no warning in %v", messages)
	}
}

// TestProtoMergeBombs times merge keys that multiply: nested merges, and a
// large merged mapping referenced many times.
func TestProtoMergeBombs(t *testing.T) {
	nested := func() string {
		var b strings.Builder
		b.WriteString("schemaVersion: scenario/v1\nvars:\n  m0: &m0 {k: v}\n")
		for i := 1; i <= 8; i++ {
			fmt.Fprintf(&b, "  m%d: &m%d {<<: [%s]}\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*m%d, ", i-1), 10), ", "))
		}
		b.WriteString("  all: {<<: *m8}\nsteps:\n  - protocol: grpc\n    request:\n      options: {<<: *m8, proto: {imports: [proto], files: [a.proto]}}\n      service: a.A\n")
		return b.String()
	}()
	repeated := func() string {
		var b strings.Builder
		b.WriteString("schemaVersion: scenario/v1\nvars:\n  m0: &m0 {k: v}\n")
		for i := 1; i <= 4; i++ {
			fmt.Fprintf(&b, "  m%d: &m%d {<<: [%s]}\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*m%d, ", i-1), 10), ", "))
		}
		b.WriteString("  s0: &s0 [*m4]\n")
		for i := 1; i <= 4; i++ {
			fmt.Fprintf(&b, "  s%d: &s%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*s%d, ", i-1), 10), ", "))
		}
		b.WriteString("steps:\n  - protocol: grpc\n    request:\n      options: {auth: {tls: *s4}, proto: {imports: [proto], files: [a.proto]}}\n      service: a.A\n")
		return b.String()
	}()
	for name, text := range map[string]string{"nested": nested, "repeated": repeated} {
		if _, d := protoSession(t, text); !raceEnabled && d > 2*time.Second {
			t.Errorf("%s: diagnostics took %v", name, d)
		}
	}
}

// TestProtoAnchorsInTheirDocument: an alias takes the last anchor of its
// name in its own document, even one after it, as scenarigo's loader does.
func TestProtoAnchorsInTheirDocument(t *testing.T) {
	text := `schemaVersion: scenario/v1
steps:
  - protocol: grpc
    request: &req {options: {proto: {imports: [proto], files: [a.proto]}}, service: a.A, method: M, message: {x: a}}
  - protocol: grpc
    request: {<<: *req, message: {x: again}}
  - protocol: grpc
    request: &req {options: {proto: {imports: [proto], files: [b.proto]}}, service: b.B, method: M, message: {y: b}}
`
	messages, _ := protoSession(t, text)
	if !slices.Contains(messages, `unknown field "x" in b.R`) {
		t.Errorf("the merged request of step 2 is not the last one of the document: %v", messages)
	}
}

// protoServer returns a server whose workspace holds proto/a.proto with the
// given text, and a function that returns the proto diagnostics of a
// scenario in it.
func protoServer(t *testing.T, proto string) func(text string) []string {
	t.Helper()
	root, file := newWorkspace(t)
	writeFile(t, filepath.Join(uriToPath(root), "proto", "a.proto"), proto)
	s := NewServer()
	s.logger = log.New(io.Discard, "", 0)
	s.rootURI = root
	return func(text string) []string {
		s.docs.Open(file("test.yaml"), 1, text)
		return diagMessages(s.protoDiagnostics(s.docs.Get(file("test.yaml"))))
	}
}

const recursiveProto = "syntax = \"proto3\";\npackage a;\nservice A { rpc M(Node) returns (Node); }\nmessage Node { string name = 1; repeated Node children = 2; }\n"

const protoStepHead = "schemaVersion: scenario/v1\nsteps:\n  - protocol: grpc\n    request:\n      options: {proto: {imports: [proto], files: [a.proto]}}\n      service: a.A\n      method: M\n"

// TestProtoSelfReferencingMessage checks a request message that holds
// itself through an alias: its keys are checked once.
func TestProtoSelfReferencingMessage(t *testing.T) {
	diagnose := protoServer(t, recursiveProto)
	if messages := diagnose(protoStepHead + "      message: &n {name: a, bogus: 1, children: [*n, *n]}\n"); !slices.Equal(messages, []string{`unknown field "bogus" in a.Node`}) {
		t.Errorf("diagnostics = %v", messages)
	}
}

// TestProtoMessageAliasBomb checks a request message whose aliases fan out
// ten times per level: what an alias brings is checked once, so the warning
// on the innermost message is reported once.
func TestProtoMessageAliasBomb(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nvars:\n  n0: &n0 {bogus: 1}\n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&b, "  n%d: &n%d {children: [%s]}\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*n%d, ", i-1), 10), ", "))
	}
	b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: *n5\n")
	diagnose := protoServer(t, recursiveProto)
	if messages := diagnose(b.String()); len(messages) != 1 {
		t.Errorf("%d diagnostics, want 1", len(messages))
	}
}

// TestProtoOptionsShareOneBudget gives many steps options whose aliases
// expand to about a ninth of the budget each, in a key the options do not
// have: the diagnostics of one file resolve at most maxResolvedValues
// option values in all, so the later steps are not checked.
func TestProtoOptionsShareOneBudget(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nvars:\n  l0: &l0 proto\n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&b, "  l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*l%d, ", i-1), 10), ", "))
	}
	b.WriteString("steps:\n")
	const steps = 20
	for range steps {
		b.WriteString("  - protocol: grpc\n    request:\n      options: {proto: {imports: [proto], files: [a.proto]}, unused: *l4}\n      service: a.A\n      method: M\n      message: {bogus: 1}\n")
	}
	diagnose := protoServer(t, recursiveProto)
	if n := len(diagnose(b.String())); n == 0 || n >= steps {
		t.Errorf("%d of %d steps were checked", n, steps)
	}
}

// TestProtoYTTTemplate checks no message of a ytt template, whose branches
// can set a field or a oneof once each.
func TestProtoYTTTemplate(t *testing.T) {
	diagnose := protoServer(t, "syntax = \"proto3\";\npackage a;\nservice A { rpc M(R) returns (R); }\nmessage R { oneof choice { string s = 1; int32 i = 2; } }\n")
	if messages := diagnose(protoStepHead + "      message:\n        #@ if data.values.use_s:\n        s: a\n        #@ else:\n        i: 1\n        #@ end\n"); len(messages) != 0 {
		t.Errorf("diagnostics = %v", messages)
	}
}

// TestProtoMergedKeysWarnOnce merges one mapping into ten messages: an
// unknown key it brings is reported once, where it is written.
func TestProtoMergedKeysWarnOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("schemaVersion: scenario/v1\nvars:\n  big: &big {u0: 1, u1: 1, u2: 1}\n")
	for i := range 10 {
		fmt.Fprintf(&b, "  m%d: &m%d {<<: *big}\n", i, i)
	}
	b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: {children: [*m0, *m1, *m2, *m3, *m4, *m5, *m6, *m7, *m8, *m9]}\n")
	diagnose := protoServer(t, recursiveProto)
	if messages := diagnose(b.String()); len(messages) != 3 {
		t.Errorf("%d diagnostics, want 3: %v", len(messages), messages)
	}
}

// TestProtoFanOutScalesLinearly checks messages that refer through aliases
// to one sequence, and to one mapping merged into many: the checks of these
// must not grow faster than the text.
func TestProtoFanOutScalesLinearly(t *testing.T) {
	sequence := func(n int) string {
		var b strings.Builder
		b.WriteString("schemaVersion: scenario/v1\nvars:\n  m: &m {name: a}\n  s: &s [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("*m, ", n), ", "))
		b.WriteString("]\n")
		b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: {children: [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("{children: *s}, ", n), ", "))
		b.WriteString("]}\n")
		return b.String()
	}
	merged := func(n int) string {
		var b strings.Builder
		b.WriteString("schemaVersion: scenario/v1\nvars:\n  big: &big {")
		for i := range n {
			fmt.Fprintf(&b, "name%d: a, ", i)
		}
		b.WriteString("name: a}\n")
		b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: {children: [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("{<<: *big}, ", n), ", "))
		b.WriteString("]}\n")
		return b.String()
	}
	for name, text := range map[string]func(int) string{"sequence": sequence, "merged": merged} {
		t.Run(name, func(t *testing.T) {
			root, file := newWorkspace(t)
			writeFile(t, filepath.Join(uriToPath(root), "proto", "a.proto"), recursiveProto)
			s := NewServer()
			s.logger = log.New(io.Discard, "", 0)
			s.rootURI = root
			assertLinear(t, 250, func(n int) time.Duration {
				s.docs.Open(file("test.yaml"), 1, text(n))
				doc := s.docs.Get(file("test.yaml"))
				start := time.Now()
				s.protoDiagnostics(doc)
				return time.Since(start)
			})
		})
	}
}

// TestProtoLongNamesScaleLinearly brings one long name into many messages
// and steps through aliases and merge keys: the names the checks of a file
// read are bounded too.
func TestProtoLongNamesScaleLinearly(t *testing.T) {
	key := func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "schemaVersion: scenario/v1\nvars:\n  big: &big {%s: 1}\n", strings.Repeat("k", 12*n))
		b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: {children: [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("{<<: *big}, ", n), ", "))
		b.WriteString("]}\n")
		return b.String()
	}
	service := func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "schemaVersion: scenario/v1\nvars:\n  svc: &svc %s\nsteps:\n", strings.Repeat("s", 12*n))
		for range n {
			b.WriteString("  - {protocol: grpc, request: {options: {proto: {imports: [proto], files: [a.proto]}}, service: *svc, method: M}}\n")
		}
		return b.String()
	}
	// A quoted key over an escaped line break: its value is short, its text
	// long.
	folded := func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "schemaVersion: scenario/v1\nvars:\n  big: &big {\"k\\\n    %sk\": 1}\n", strings.Repeat(" ", 12*n))
		b.WriteString(strings.TrimPrefix(protoStepHead, "schemaVersion: scenario/v1\n") + "      message: {children: [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("{<<: *big}, ", n), ", "))
		b.WriteString("]}\n")
		return b.String()
	}
	for name, text := range map[string]func(int) string{"key": key, "service": service, "folded": folded} {
		t.Run(name, func(t *testing.T) {
			root, file := newWorkspace(t)
			writeFile(t, filepath.Join(uriToPath(root), "proto", "a.proto"), recursiveProto)
			s := NewServer()
			s.logger = log.New(io.Discard, "", 0)
			s.rootURI = root
			assertLinear(t, 250, func(n int) time.Duration {
				s.docs.Open(file("test.yaml"), 1, text(n))
				doc := s.docs.Get(file("test.yaml"))
				start := time.Now()
				s.protoDiagnostics(doc)
				return time.Since(start)
			})
		})
	}
}
