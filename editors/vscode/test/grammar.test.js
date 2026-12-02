// Tokenizes YAML documents with a YAML grammar and the injection grammars,
// registered from package.json as VS Code registers them, using the TextMate
// engine and the Oniguruma regular expressions VS Code uses. The injection
// selectors, injectTo and the patterns are all exercised.
//
// The YAML grammar is the TextMate one from the tm-grammars package. Some
// VS Code versions ship another one (extensions/yaml/syntaxes in the VS Code
// repository); set
// YAML_GRAMMAR_DIR to a directory holding its files to run the test with it.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const oniguruma = require('vscode-oniguruma');
const textmate = require('vscode-textmate');

const root = path.join(__dirname, '..');
const manifest = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8'));
const TEMPLATE = 'meta.embedded.template.scenarigo';

// grammarFiles maps scope names to grammar files: the YAML grammars and the
// grammars of the extension.
function grammarFiles() {
  const files = {};
  const dir = process.env.YAML_GRAMMAR_DIR;
  if (dir) {
    for (const name of fs.readdirSync(dir).filter((n) => n.endsWith('.json'))) {
      const file = path.join(dir, name);
      const { scopeName } = JSON.parse(fs.readFileSync(file, 'utf8'));
      if (scopeName) {
        files[scopeName] = file;
      }
    }
  } else {
    files['source.yaml'] = require.resolve('tm-grammars/grammars/yaml.json');
  }
  for (const g of manifest.contributes.grammars) {
    files[g.scopeName] = path.join(root, g.path);
  }
  return files;
}

async function main() {
  const wasm = fs.readFileSync(require.resolve('vscode-oniguruma/release/onig.wasm')).buffer;
  await oniguruma.loadWASM(wasm);
  const files = grammarFiles();
  const registry = new textmate.Registry({
    onigLib: Promise.resolve({
      createOnigScanner: (sources) => new oniguruma.OnigScanner(sources),
      createOnigString: (s) => new oniguruma.OnigString(s),
    }),
    loadGrammar: async (scopeName) =>
      files[scopeName] ? textmate.parseRawGrammar(fs.readFileSync(files[scopeName], 'utf8'), files[scopeName]) : null,
    getInjections: (scopeName) =>
      manifest.contributes.grammars.filter((g) => (g.injectTo || []).includes(scopeName)).map((g) => g.scopeName),
  });
  const yaml = await registry.loadGrammar('source.yaml');
  assert.ok(yaml, 'no YAML grammar');

  // tokens returns the tokens of a YAML document as [line, text, scopes].
  const tokens = (doc) => {
    const out = [];
    let state = textmate.INITIAL;
    doc.split('\n').forEach((line, i) => {
      const r = yaml.tokenizeLine(line, state);
      for (const t of r.tokens) {
        out.push([i, line.slice(t.startIndex, t.endIndex), t.scopes]);
      }
      state = r.ruleStack;
    });
    return out;
  };
  // scopes returns the scopes of the n-th token of a document whose text is
  // text, on the given line when there is one.
  const scopes = (doc, text, { line, n = 0 } = {}) => {
    const found = tokens(doc).filter(([l, t]) => t === text && (line === undefined || l === line));
    assert.ok(found.length > n, `no token ${JSON.stringify(text)} in ${JSON.stringify(tokens(doc).map(([l, t, s]) => [l, t, s.at(-1)]))}`);
    return found[n][2];
  };
  const innermost = (doc, text, opts) => scopes(doc, text, opts).at(-1);
  const inTemplate = (doc, text, opts) => scopes(doc, text, opts).includes(TEMPLATE);

  // Templates in plain, quoted and block scalars.
  const doc = [
    'url: http://{{vars.host}}/{{size(steps.login.result) ?? 0}}',
    'q: \'{{ "a}}b" }}\'',
    'u: "{{vars.名前 && assert.contains <-}}"',
    'block: |',
    '  {{myvars.x}}',
  ].join('\n');
  assert.equal(innermost(doc, '{{'), 'punctuation.section.embedded.begin.scenarigo');
  assert.equal(innermost(doc, 'vars'), 'variable.language.scenarigo');
  assert.equal(innermost(doc, 'host'), 'variable.other.property.scenarigo');
  assert.equal(innermost(doc, 'size'), 'support.function.builtin.scenarigo');
  assert.equal(innermost(doc, '??'), 'keyword.operator.scenarigo');
  assert.equal(innermost(doc, '0'), 'constant.numeric.scenarigo');
  assert.equal(innermost(doc, 'a}}b'), 'string.quoted.double.scenarigo');
  assert.equal(innermost(doc, '名前'), 'variable.other.property.scenarigo');
  assert.equal(innermost(doc, '<-'), 'keyword.operator.scenarigo');
  assert.ok(inTemplate(doc, '{{', { line: 4 }), 'no template in a block scalar');
  // A name that only ends like a root is not a root.
  assert.ok(
    !tokens(doc).some(([l, , s]) => l === 4 && s.at(-1) === 'variable.language.scenarigo'),
    'myvars is not a root name',
  );

  // Template strings have no escapes: "C:\" ends at the second quote.
  const escapes = ["p: '{{ \"C:\\\" + vars.dir }}'", 'block: |', '  {{ "C:\\" + vars.dir }} more', '  next line', 'after: x'].join('\n');
  assert.equal(innermost(escapes, 'dir', { line: 0 }), 'variable.other.property.scenarigo');
  assert.ok(!inTemplate(escapes, "'", { line: 0, n: 1 }), 'the closing quote of the YAML string is in the template');
  assert.equal(innermost(escapes, 'dir', { line: 2 }), 'variable.other.property.scenarigo');
  assert.ok(!tokens(escapes).some(([l, , s]) => l >= 3 && s.includes(TEMPLATE)), 'the template goes on after its line');

  // In a double-quoted YAML string, a template string is written \"x\".
  const doubleQuoted = 'd: "{{ \\"x\\" }}" # comment';
  const comment = (d) => tokens(d).filter(([, t]) => t.includes('comment'));
  assert.equal(innermost(doubleQuoted, 'x'), 'string.quoted.double.scenarigo', JSON.stringify(tokens(doubleQuoted)));
  assert.ok(comment(doubleQuoted).length > 0 && !comment(doubleQuoted).some(([, , s]) => s.includes(TEMPLATE)), JSON.stringify(tokens(doubleQuoted)));

  // A template string holding {{ does not open a template in the template,
  // in a plain, a single-quoted and a double-quoted scalar.
  for (const nested of ['c: a {{ "{{" }} # comment', "c: '{{ \"{{\" }}' # comment", 'c: "{{ \\"{{\\" }}" # comment']) {
    const all = JSON.stringify(tokens(nested));
    assert.ok(comment(nested).length > 0 && !comment(nested).some(([, , s]) => s.includes(TEMPLATE)), all);
    const inner = scopes(nested, '{{', { n: 1 });
    assert.equal(inner.filter((s) => s === TEMPLATE).length, 1, all);
    assert.ok(!inner.includes('punctuation.section.embedded.begin.scenarigo'), all);
  }

  // An unclosed template or template string ends with its line, and in a
  // quoted scalar with the scalar, so that the rest of the document stays
  // YAML while a template is being typed.
  const keyOf = (d, key) => scopes(d, key).at(-1);
  const unclosed = [
    ["a: '{{ \"abc }}'", 'b: c'],
    ['a: "{{ \\"abc }}"', 'b: c'],
    ['a: |', '  {{ vars.x', '  more', 'b: c'],
    ['a: {{vars.x', 'b: c'],
    ['a: |', '  {{ "abc', '  more', 'b: c'],
    ['a: {{ "abc', 'b: c'],
    ['k: "{{ \\"C:\\\\"', 'b: c'],
    // A backslash escaped in YAML: the quote after it closes the scalar.
    ['k: "{{ a\\\\" # c', 'b: c'],
  ];
  for (const lines of unclosed) {
    const d = lines.join('\n');
    assert.equal(keyOf(d, 'b'), 'entity.name.tag.yaml', JSON.stringify(tokens(d)));
    assert.ok(!tokens(d).some(([l, , s]) => s.includes(TEMPLATE) && !lines[l].includes('{{')), JSON.stringify(tokens(d)));
    assert.ok(!comment(d).some(([, , s]) => s.includes(TEMPLATE)), JSON.stringify(tokens(d)));
  }
  // A quoted scalar that goes on to the next line: the template and the
  // template string end with their line.
  for (const d of ["host: '{{env.HOST\n  b'", "host: '{{ \"abc\n  b'", 'host: "{{env.HOST\n  b"', 'host: "{{ \\"abc\n  b"']) {
    assert.ok(!tokens(d).some(([l, , s]) => l > 0 && s.includes(TEMPLATE)), `${d}: ${JSON.stringify(tokens(d))}`);
  }

  // Escapes: \{ is a brace, not a template; \\ is a backslash, so
  // \\{{ is a backslash before a template. A double-quoted scalar escapes
  // the backslashes once more.
  const escaped = [
    ["k: '\\{{vars.x}}'", false],
    ['k: \\{{vars.x}}', false],
    ["k: '\\\\{{vars.x}}'", true],
    ['k: "\\\\{{vars.x}}"', false],
    ['k: "\\\\\\\\{{vars.x}}"', true],
    ['k: "\\"{{vars.x}}"', true],
  ];
  for (const [d, template] of escaped) {
    assert.equal(tokens(d).some(([, t, s]) => t === 'vars' && s.includes(TEMPLATE)), template, `${d}: ${JSON.stringify(tokens(d))}`);
  }

  // A single-quoted scalar with '' in and around a template.
  const quotes = "q: 'it''s {{ \"a''b\" }} ok'\nb: c";
  assert.equal(innermost(quotes, 'b', { line: 1 }), 'entity.name.tag.yaml', JSON.stringify(tokens(quotes)));
  assert.equal(innermost(quotes, 'a', { line: 0 }), 'string.quoted.double.scenarigo', JSON.stringify(tokens(quotes)));
  const quotedInTemplate = "q: '{{ vars.x == ''a'' }}' # c";
  assert.ok(inTemplate(quotedInTemplate, '}}'), JSON.stringify(tokens(quotedInTemplate)));

  // The injection takes priority over the YAML grammar (L:), also on the
  // continuation line of a plain scalar.
  const continued = 'p: plain\n  {{vars.x}}';
  assert.equal(innermost(continued, 'vars'), 'variable.language.scenarigo', JSON.stringify(tokens(continued)));

  // Comments are not templates.
  assert.ok(!tokens('# {{vars.x}}').some(([, , s]) => s.includes(TEMPLATE)));

  console.log(`grammar ok (${process.env.YAML_GRAMMAR_DIR ? 'YAML grammar of ' + process.env.YAML_GRAMMAR_DIR : 'tm-grammars YAML grammar'})`);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
