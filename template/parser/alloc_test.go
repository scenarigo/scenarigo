package parser

import (
	"runtime"
	"strings"
	"testing"
)

// TestParserAllocation checks that parsing a short template does not
// allocate a read buffer of bufio's default size: the language server
// parses every template of a document on each change.
func TestParserAllocation(t *testing.T) {
	for _, src := range []string{`{{a}}`, `{{vars.host}}/api/v1/items/{{request.query.id}}`} {
		const calls = 100
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for range calls {
			if _, err := NewParser(strings.NewReader(src)).Parse(); err != nil {
				t.Fatal(err)
			}
		}
		runtime.ReadMemStats(&after)
		if got := (after.TotalAlloc - before.TotalAlloc) / calls; got > 2048 {
			t.Errorf("%q: %d B/op, want at most 2048", src, got)
		}
	}
}
