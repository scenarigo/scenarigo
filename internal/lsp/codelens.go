package lsp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/scenarigo/scenarigo/internal/lsp/yamlutil"
	"github.com/scenarigo/scenarigo/schema"
)

// Code lenses.
//
// A scenario file gets a "Run" lens on its schemaVersion line. The
// lens names a command of the client, scenarigo.runScenario, which the VS
// Code extension implements by running `scenarigo run <file>` as a task:
// the server never runs a scenario, and opening a file runs nothing until
// the user clicks the lens.

// The schemaVersion values of scenarigo.yaml and of the files `scenarigo
// run` runs; it accepts ytt/v1 when scenarigo.yaml enables ytt.
const (
	configSchemaVersion   = "config/v1"
	scenarioSchemaVersion = "scenario/v1"
	yttSchemaVersion      = "ytt/v1"
)

// runScenarioCommand is the client command of the Run lens.
const runScenarioCommand = "scenarigo.runScenario"

func (s *Server) handleCodeLens(req *Request) {
	var params CodeLensParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.sendResponse(req.ID, nil, invalidParams("codeLens", err))
		return
	}
	lenses := []CodeLens{}
	if doc := s.docs.Get(params.TextDocument.URI); doc != nil && s.runReads(uriToPath(doc.URI)) {
		if line, ok := runnableLine(doc.Text); ok {
			lenses = append(lenses, CodeLens{
				Range:   Range{Start: Position{Line: line}, End: Position{Line: line}},
				Command: &Command{Title: "Run", Command: runScenarioCommand, Arguments: []any{doc.URI}},
			})
		}
	}
	s.sendResponse(req.ID, lenses, nil)
}

// yamlFileName matches the names `scenarigo run` reads: it skips other files,
// also one given by name, and reports success.
var yamlFileName = regexp.MustCompile(`(?i)\.ya?ml$`)

// runReads reports whether `scenarigo run <path>` reads the file, run from
// the directory the VS Code extension chooses: the nearest one with a
// scenarigo.yaml, from the file up to its workspace folder. scenarigo skips
// a file whose name is not .yaml or .yml, and one that input.excludes of
// that scenarigo.yaml matches, and reports success with no output, so such
// a file gets no lens. A scenarigo.yaml the server does not read (one out of
// the scope of configExcludes, such as one larger than 4 KiB) or cannot read
// leaves the lens.
func (s *Server) runReads(path string) bool {
	if path == "" || !yamlFileName.MatchString(path) {
		return false
	}
	dir, ok := s.runDirectory(path)
	if !ok {
		return true
	}
	// The clients save the scenario before they run it, not scenarigo.yaml:
	// the run reads it from disk.
	data, ok := readScannedFile(filepath.Join(dir, "scenarigo.yaml"))
	if !ok {
		return true
	}
	excludes, ok := configExcludes(string(data))
	if !ok {
		return true
	}
	name, err := filepath.Rel(dir, path)
	if err != nil {
		name = path
	}
	for _, re := range excludes {
		if re.MatchString(name) {
			return false
		}
	}
	return true
}

// runDirectory returns the nearest directory with a scenarigo.yaml, from the
// directory of path up to its innermost workspace folder, or up to the root
// for a file outside every folder, as the VS Code extension chooses it.
func (s *Server) runDirectory(path string) (string, bool) {
	stop := ""
	if folders := s.containingFolders(path); len(folders) > 0 {
		stop = folderPath(folders[0])
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "scenarigo.yaml")); err == nil {
			return dir, true
		}
		if dir == stop || filepath.Dir(dir) == dir {
			return "", false
		}
	}
}

// configExcludes returns the patterns of input.excludes that scenarigo
// matches a path against, up to the first one left without a regexp, where
// scenarigo stops. They come from the decoder and the types of scenarigo's
// loader, into a type that holds input alone: the loader would also fill
// protocols and plugins, whose cost grows faster than the text. Without an
// alias, the patterns are the loader's whenever it accepts the file. It
// reports false when the decoder fails or panics, and when the text is out of
// scope: larger than maxConfigExcludesSize, not read by yamlutil.Parse, more
// than one document (which the loader rejects), or with an alias (which the
// decoder expands without a bound, and resolves by the order of its fields).
func configExcludes(text string) ([]*regexp.Regexp, bool) {
	if len(text) > maxConfigExcludesSize {
		return nil, false
	}
	parsed := yamlutil.Parse(text)
	if parsed == nil || parsed.File == nil || len(parsed.File.Docs) != 1 || hasAlias(parsed.File.Docs[0]) {
		return nil, false
	}
	var cfg struct {
		Input schema.InputConfig `yaml:"input"`
	}
	err := errors.New("the decoder panicked")
	func() {
		// The decoder panics on some tagged values: the file is one the user
		// is editing, and the server has to outlive it.
		defer func() { _ = recover() }()
		err = yaml.NodeToValue(parsed.File.Docs[0].Body, &cfg, yaml.UseOrderedMap())
	}()
	if err != nil {
		return nil, false
	}
	var out []*regexp.Regexp
	for _, p := range cfg.Input.Excludes {
		if p.Regexp == nil {
			break
		}
		out = append(out, p.Regexp)
	}
	return out, true
}

// maxConfigExcludesSize is the largest scenarigo.yaml read for its excludes.
// The decoder formats each pattern with a walk over the whole file, with
// terms that grow faster than the text (comment runs, nested merge keys): a
// crafted file of 4 KiB takes it about 0.4 s, and one of 8 KiB 1.5 s.
const maxConfigExcludesSize = 4 << 10

// runnableLine returns the line of the first top-level schemaVersion key of
// a scenario file: scenario/v1 or ytt/v1, not a configuration file or
// another tool's YAML that also has a schemaVersion (a devfile). Only a key
// at the start of a line counts, so that an indented one (in a block scalar
// or a nested mapping) does not. The text is read line by line, so a file
// that does not parse still gets the lens.
func runnableLine(text string) (int, bool) {
	for i, line := range strings.Split(text, "\n") {
		value, ok := strings.CutPrefix(line, "schemaVersion:")
		if !ok {
			continue
		}
		switch schemaVersionValue(value) {
		case scenarioSchemaVersion, yttSchemaVersion:
			return i, true
		default:
			return 0, false
		}
	}
	return 0, false
}

// schemaVersionValue returns the value of a schemaVersion line: without a
// comment (after a space or a tab), an anchor or a tag, and quotes.
func schemaVersionValue(value string) string {
	value = strings.TrimSpace(value)
	// Properties: an anchor and a tag, in either order.
	for range 2 {
		if strings.HasPrefix(value, "&") || strings.HasPrefix(value, "!") {
			_, value, _ = strings.Cut(value, " ")
			value = strings.TrimSpace(value)
		}
	}
	if !strings.HasPrefix(value, `"`) && !strings.HasPrefix(value, "'") {
		for i := 1; i < len(value); i++ {
			if value[i] == '#' && (value[i-1] == ' ' || value[i-1] == '\t') {
				value = value[:i]
				break
			}
		}
	}
	return plainScalar(value)
}
