package lsp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/scenarigo/scenarigo/schema"
)

// TestConfigExcludesAgreesWithTheLoader checks that the Run lens reads the
// patterns of input.excludes that scenarigo matches: those the loader
// decodes, up to the first it leaves without a regexp, where scenarigo
// stops. When the loader rejects input, the server must not claim to know.
func TestConfigExcludesAgreesWithTheLoader(t *testing.T) {
	for _, excludes := range []string{
		`['a\.yaml$', 'b']`,
		`[]`,
		`~`,
		`[0x61, 0o17, 017, 1_000, 1.50, 1e3, .nan, -.inf, TRUE, True, yes]`,
		`[!!str 0x61, !!str TRUE, !!int '0x61', !!int '12', !!float 1, !!binary YQ==]`,
		`[!!null 'zzz', 'c']`,
		`[!!null ~, 'c']`,
		`['a', ~, 'b']`,
		`[~, 'a']`,
		`['a', null, 'b']`,
		`["a\tb", 'a\tb', "\ta"]`,
		`[|-
      a
    , 'b']`,
		`['(']`,
		`['a', '(']`,
		`[~, '(']`,
		`[{a: b}]`,
		`[[x]]`,
		`'a'`,
	} {
		t.Run(excludes, func(t *testing.T) {
			agreesWithTheLoader(t, "schemaVersion: config/v1\ninput:\n  excludes: "+excludes+"\n")
		})
	}
	// The rest of the file: keys, merge keys, and files the server does not read.
	for name, text := range map[string]string{
		"a merged mapping":                          "schemaVersion: config/v1\ninput:\n  <<: {excludes: ['a']}\n",
		"a tagged merge key":                        "schemaVersion: config/v1\ninput:\n  !!merge <<: {excludes: ['a']}\n",
		"input merged at the top":                   "schemaVersion: config/v1\n<<: {input: {excludes: ['a']}}\n",
		"a number for a top-level key":              "schemaVersion: config/v1\ninput:\n  excludes: ['a']\n0: x\n",
		"a bool for a key of input":                 "schemaVersion: config/v1\ninput:\n  excludes: ['a']\n  true: x\n",
		"a null for a merged key":                   "schemaVersion: config/v1\ninput:\n  <<: {excludes: ['a'], ~: x}\n",
		"a key that a merge also has":               "schemaVersion: config/v1\ninput:\n  <<: {excludes: ['b']}\n  excludes: ['a']\n",
		"a file that does not parse":                "schemaVersion: config/v1\ninput: [\n",
		"two documents":                             "schemaVersion: config/v1\ninput:\n  excludes: ['a']\n---\nschemaVersion: config/v1\n",
		"a value the decoder rejects outside input": "schemaVersion: config/v1\nvars: {b: !!bool x}\ninput:\n  excludes: ['a']\n",
	} {
		t.Run(name, func(t *testing.T) {
			agreesWithTheLoader(t, text)
		})
	}
}

func agreesWithTheLoader(t *testing.T, text string) {
	t.Helper()
	dir := t.TempDir()
	got, ok := configExcludes(text)
	cfg, err := schema.LoadConfigFromReader(strings.NewReader(text), dir)
	if err != nil {
		if ok {
			t.Fatalf("the loader fails (%v), but the server read %v", err, got)
		}
		return
	}
	if !ok {
		t.Fatalf("the server could not read what the loader reads: %v", cfg.Input.Excludes)
	}
	var want []string
	for _, re := range cfg.Input.Excludes {
		if re.Regexp == nil {
			break
		}
		want = append(want, re.String())
	}
	var gotPatterns []string
	for _, re := range got {
		gotPatterns = append(gotPatterns, re.String())
	}
	if !slices.Equal(gotPatterns, want) {
		t.Errorf("patterns = %q, want %q", gotPatterns, want)
	}
}

// TestConfigExcludesWithoutAClaim checks the inputs the server does not
// read: a file with an alias anywhere, which the loader would expand without
// a bound, where merge keys can multiply; and values on which the loader's
// decoder panics.
func TestConfigExcludesWithoutAClaim(t *testing.T) {
	var merges strings.Builder
	merges.WriteString("schemaVersion: config/v1\nvars:\n  m0: &m0 {a: 1, b: 2}\n")
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(&merges, "  m%d: &m%d {<<: [*m%d, *m%d, *m%d, *m%d, *m%d, *m%d, *m%d, *m%d, *m%d, *m%d]}\n", i, i, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1, i-1)
	}
	merges.WriteString("  q: &q a\ninput:\n  excludes: [*q]\n")
	for name, text := range map[string]string{
		"an alias to a pattern":        "schemaVersion: config/v1\nvars:\n  q: &q qq\ninput:\n  excludes: ['a', *q]\n",
		"a tag on an alias":            "schemaVersion: config/v1\nvars:\n  q: &q qq\ninput:\n  excludes: [!!str *q]\n",
		"an alias to the list":         "schemaVersion: config/v1\nvars:\n  l: &l ['a']\ninput:\n  excludes: *l\n",
		"merge keys that multiply":     merges.String(),
		"an alias inside the list":     "schemaVersion: config/v1\ninput:\n  excludes: [&n 'a', *n]\n",
		"an alias merged":              "schemaVersion: config/v1\nvars:\n  b: &b {excludes: ['a']}\ninput:\n  <<: *b\n",
		"an alias for input":           "schemaVersion: config/v1\nvars:\n  i: &i {excludes: ['a']}\ninput: *i\n",
		"an alias key":                 "schemaVersion: config/v1\nvars:\n  k: &k input\n*k :\n  excludes: ['a']\n",
		"an alias away from input":     "schemaVersion: config/v1\nvars:\n  a: &a x\n  b: *a\ninput:\n  excludes: ['a']\n",
		"a tagged scalar for the list": "schemaVersion: config/v1\ninput:\n  excludes: !!str 'a'\n",
		"a tagged null for the list":   "schemaVersion: config/v1\ninput:\n  excludes: !!null ~\n",
		"a custom tag for the list":    "schemaVersion: config/v1\ninput:\n  excludes: !foo a\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := configExcludes(text); ok {
				t.Errorf("read %v", got)
			}
		})
	}
}

// TestConfigExcludesOfARejectedConfiguration checks files that the loader
// rejects for something its decoder accepts: the server does not check for
// unknown keys, nor what the loader checks after decoding, and reads them.
func TestConfigExcludesOfARejectedConfiguration(t *testing.T) {
	for name, text := range map[string]string{
		"an unknown key":             "schemaVersion: config/v1\nfoo: x\ninput:\n  excludes: ['a']\n",
		"an unknown key of input":    "schemaVersion: config/v1\ninput:\n  excludes: ['a']\n  foo: x\n",
		"a scenario that is missing": "schemaVersion: config/v1\nscenarios: [missing.yaml]\ninput:\n  excludes: ['a']\n",
		"another schemaVersion":      "schemaVersion: scenario/v1\ninput:\n  excludes: ['a']\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := schema.LoadConfigFromReader(strings.NewReader(text), t.TempDir()); err == nil {
				t.Fatal("the loader accepts the file")
			}
			got, ok := configExcludes(text)
			if !ok || len(got) != 1 || got[0].String() != "a" {
				t.Errorf("got %v, %t, want [a]", got, ok)
			}
		})
	}
}

// TestConfigExcludesOfALargeFile checks the size past which the server does
// not read scenarigo.yaml: the decoder walks the whole file for each pattern,
// with terms that grow faster than the text (comment runs, nested merges).
func TestConfigExcludesOfALargeFile(t *testing.T) {
	const head = "schemaVersion: config/v1\ninput:\n  excludes: ['a']\nvars:\n  v: "
	for name, tt := range map[string]struct {
		size int
		read bool
	}{
		"4 KiB":        {4 << 10, true},
		"4 KiB plus 1": {4<<10 + 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			text := head + strings.Repeat("x", tt.size-len(head)-1) + "\n"
			if got, ok := configExcludes(text); ok != tt.read || ok && len(got) != 1 {
				t.Errorf("got %v, %t from %d bytes, want read = %t", got, ok, len(text), tt.read)
			}
		})
	}
}
