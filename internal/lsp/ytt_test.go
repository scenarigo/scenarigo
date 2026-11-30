package lsp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/scenarigo/scenarigo/schema"
)

// TestConfigYTTOf_AgreesWithLoader checks configYTTOf against
// schema.LoadConfigFromReader on configurations that the loader accepts.
func TestConfigYTTOf_AgreesWithLoader(t *testing.T) {
	tests := map[string]string{
		"true":                           "input:\n  yaml:\n    ytt:\n      enabled: true\n",
		"false":                          "input:\n  yaml:\n    ytt:\n      enabled: false\n",
		"TRUE":                           "input:\n  yaml:\n    ytt:\n      enabled: TRUE\n",
		"null":                           "input:\n  yaml:\n    ytt:\n      enabled: null\n",
		"no enabled":                     "input:\n  yaml:\n    ytt:\n      defaultFiles: [a.yaml]\n",
		"no input":                       "vars:\n  ytt: 1\n",
		"bool tag":                       "input:\n  yaml:\n    ytt:\n      enabled: !!bool true\n",
		"quoted keys":                    "\"input\":\n  'yaml':\n    \"ytt\":\n      \"enabled\": true\n",
		"escaped key":                    "input:\n  yaml:\n    \"\\x79tt\":\n      enabled: true\n",
		"flow":                           "input: {yaml: {ytt: {enabled: true}}}\n",
		"alias":                          "vars:\n  on: &on true\ninput:\n  yaml:\n    ytt:\n      enabled: *on\n",
		"merge key":                      "vars:\n  y: &y {enabled: true}\ninput:\n  yaml:\n    ytt:\n      <<: *y\n",
		"tagged merge key":               "vars:\n  y: &y {enabled: true}\ninput:\n  yaml:\n    ytt:\n      !!merge <<: *y\n",
		"complex key":                    "input:\n  yaml:\n    ytt:\n      ? enabled\n      : true\n",
		"merge at the top":               "vars:\n  i: &i {input: {yaml: {ytt: {enabled: true}}}}\n<<: *i\n",
		"yes":                            "input:\n  yaml:\n    ytt:\n      enabled: !!bool yes\n",
		"bool tag quoted":                "input:\n  yaml:\n    ytt:\n      enabled: !!bool \"true\"\n",
		"anchor redefined later":         "vars:\n  a: &X true\ninput:\n  yaml:\n    ytt:\n      enabled: *X\noutput:\n  verbose: &X false\n",
		"anchor redefined later to true": "vars:\n  a: &X false\ninput:\n  yaml:\n    ytt:\n      enabled: *X\noutput:\n  verbose: &X true\n",
		"anchor redefined before":        "vars:\n  a: &X true\n  b: &X false\ninput:\n  yaml:\n    ytt:\n      enabled: *X\n",
		"anchor redefined after its use": "input:\n  yaml:\n    ytt:\n      enabled: &X true\nvars:\n  a: &X false\nsecrets:\n  z: *X\n",
		"input alias":                    "vars:\n  i: &i {yaml: {ytt: {enabled: true}}}\ninput: *i\n",
		"ytt alias":                      "vars:\n  i: &i {enabled: true}\ninput:\n  yaml:\n    ytt: *i\n",
		"anchored input":                 "input: &i\n  yaml:\n    ytt:\n      enabled: true\n",
		"tagged key":                     "input:\n  yaml:\n    ytt:\n      !!str enabled: true\n",
		"anchored key":                   "input:\n  yaml:\n    ytt:\n      &k enabled: true\n",
		"alias key":                      "vars:\n  k: &k enabled\ninput:\n  yaml:\n    ytt:\n      *k : true\n",
		"merge of a merge":               "vars:\n  b: &b {enabled: true}\n  c: &c {<<: *b}\ninput:\n  yaml:\n    ytt:\n      <<: *c\n",
		"merge at yaml":                  "vars:\n  b: &b {ytt: {enabled: true}}\ninput:\n  yaml:\n    <<: *b\n",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			text := "schemaVersion: config/v1\n" + body
			cfg, err := schema.LoadConfigFromReader(strings.NewReader(text), t.TempDir())
			if err != nil {
				t.Fatalf("the loader rejects the configuration: %s", err)
			}
			want := yttDisabled
			if cfg.Input.YAML.YTT.Enabled {
				want = yttEnabled
			}
			if got := configYTTOf(text); got != want {
				t.Errorf("got %d, the loader reads enabled=%t", got, cfg.Input.YAML.YTT.Enabled)
			}
		})
	}
}

// TestConfigYTTOf reads configurations that the loader does not accept, or
// that the view cannot read as the loader does, and the boundary next to them.
func TestConfigYTTOf(t *testing.T) {
	const enabled = "input:\n  yaml:\n    ytt:\n      enabled: true\n"
	// The decoder of go-yaml takes over 4 GiB on this one, under the size the
	// server reads of a file: each {<<: *X} copies the entries of N again.
	var cycle strings.Builder
	cycle.WriteString("schemaVersion: config/v1\nvars:\n  x1: &X 0\n  n: &N\n    ref: *X\n    big: {")
	for i := range 40000 {
		fmt.Fprintf(&cycle, "k%d: 0, ", i)
	}
	cycle.WriteString("}\n  x2: &X {<<: *N}\n  uses:\n")
	for range 14000 {
		cycle.WriteString("    - {<<: *X}\n")
	}
	cycle.WriteString(enabled)
	tests := map[string]struct {
		text string
		want configYTT
	}{
		"an anchor redefined into a cycle": {cycle.String(), yttEnabled},
		// The loader takes one document, and a document can merge what the
		// ones before it hold, so that reading each would take their product.
		"enabled in a later document":         {"schemaVersion: config/v1\n---\nschemaVersion: config/v1\n" + enabled, yttUnknown},
		"disabled in a document merged later": {"schemaVersion: config/v1\nvars: &v\n  input: {yaml: {ytt: {enabled: false}}}\n---\n<<: *v\n", yttUnknown},
		"more documents without ytt":          {"schemaVersion: config/v1\n---\nvars: {a: 1}\n", yttDisabled},
		// The loader reads true behind any number of tags.
		"enabled behind 16 tags": {"schemaVersion: config/v1\ninput:\n  yaml:\n    ytt:\n      enabled: " + strings.Repeat("!!bool ", 16) + "true\n", yttUnknown},
		"enabled behind 15 tags": {"schemaVersion: config/v1\ninput:\n  yaml:\n    ytt:\n      enabled: " + strings.Repeat("!!bool ", 15) + "true\n", yttEnabled},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if len(tt.text) > maxScannedFileSize {
				t.Fatalf("%d bytes, over what the server reads", len(tt.text))
			}
			if got := configYTTOf(tt.text); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}
