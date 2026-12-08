package scenarigo

import (
	"bytes"
	gocontext "context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/sergi/go-diff/diffmatchpatch"

	"github.com/scenarigo/scenarigo/context"
	"github.com/scenarigo/scenarigo/internal/testutil"
	"github.com/scenarigo/scenarigo/plugin"
	"github.com/scenarigo/scenarigo/reporter"
	"github.com/scenarigo/scenarigo/schema"
)

func TestRunnerWithScenarios(t *testing.T) {
	scenariosPath := filepath.Join("test", "e2e", "testdata", "scenarios")
	runner, err := NewRunner(WithScenarios(scenariosPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.scenarioFiles) == 0 {
		t.Fatal("failed to set scenario files")
	}
	for _, file := range runner.scenarioFiles {
		if !yamlPattern.MatchString(file) {
			t.Fatalf("invalid scenario file: %s", file)
		}
	}
}

func TestRunnerWithOptionsFromEnv(t *testing.T) {
	t.Setenv("SCENARIGO_COLOR", "true")
	runner, err := NewRunner(
		WithOptionsFromEnv(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !runner.colorConfig.IsEnabled() {
		t.Fatalf("failed to set colorConfig from env")
	}
}

func TestRunner(t *testing.T) {
	tests := map[string]struct {
		path   string
		yaml   string
		config *schema.Config
		setup  func(*context.Context) func(*context.Context)
	}{
		"run step with include": {
			path: filepath.Join("testdata", "use_include.yaml"),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"continue on error": {
			config: &schema.Config{
				Scenarios: []string{
					filepath.Join("testdata", "continue_on_error.yaml"),
				},
			},
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"run with yaml": {
			yaml: `
---
title: /echo
vars:
  var2: '{{"VAR2"}}'
secrets:
  sec2: '{{"SEC2"}}'
steps:
- title: POST /echo
  vars:
    var3: '{{"VAR3"}}'
  secrets:
    sec3: '{{"SEC3"}}'
  protocol: http
  request:
    method: POST
    url: "{{env.TEST_ADDR}}/echo"
    body:
      message: '{{vars.var1}} {{secrets.sec1}} {{vars.var2}} {{secrets.sec2}} {{vars.var3}} {{secrets.sec3}}'
  expect:
    code: 200
    body:
      message: '{{request.body.message}}'
`,
			config: parseConfig(t, `
schemaVersion: config/v1
vars:
  var1: '{{"VAR1"}}'
secrets:
  sec1: '{{"SEC1"}}'
`),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"scenario-level retry": {
			yaml: `
---
title: /echo
steps:
- title: POST /echo
  protocol: http
  request:
    method: POST
    url: "{{env.TEST_ADDR}}/echo"
    body:
      message: hello
  expect:
    code: 200
    body:
      message: '{{request.body.message}}'
retry:
  constant:
    interval: 10ms
    maxRetries: 1
`,
			config: parseConfig(t, `
schemaVersion: config/v1
vars:
  var1: '{{"VAR1"}}'
secrets:
  sec1: '{{"SEC1"}}'
`),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"global vars and secrets cloned per scenario": {
			yaml: `
---
title: Scenario 1
steps:
- title: POST /echo
  vars:
    message: '{{vars.shared.message}}'
    secret: '{{secrets.shared.value}}'
  bind:
    vars:
      shared:
        message: scenario-1
    secrets:
      shared:
        value: scenario-1-secret
  protocol: http
  request:
    method: POST
    url: "{{env.TEST_ADDR}}/echo"
    body:
      message: '{{vars.message}}'
      secret: '{{vars.secret}}'
  expect:
    code: 200
    body:
      message: original-message
      secret: original-secret
---
title: Scenario 2
steps:
- title: POST /echo
  vars:
    message: '{{vars.shared.message}}'
    secret: '{{secrets.shared.value}}'
  protocol: http
  request:
    method: POST
    url: "{{env.TEST_ADDR}}/echo"
    body:
      message: '{{vars.message}}'
      secret: '{{vars.secret}}'
  expect:
    code: 200
    body:
      message: original-message
      secret: original-secret
`,
			config: parseConfig(t, `
schemaVersion: config/v1
vars:
  shared:
    message: original-message
secrets:
  shared:
    value: original-secret
`),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"exclude all files": {
			config: &schema.Config{
				Scenarios: []string{
					filepath.Join("testdata", "use_include_error.yaml"),
				},
				Input: schema.InputConfig{
					Excludes: []schema.Regexp{
						{
							Regexp: regexp.MustCompile(`\.yaml$`),
						},
					},
				},
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var opts []func(*Runner) error
			if test.path != "" {
				opts = append(opts, WithScenarios(test.path))
			}
			if test.yaml != "" {
				opts = append(opts, WithScenariosFromReader(strings.NewReader(test.yaml)))
			}
			if test.config != nil {
				opts = append(opts, WithConfig(test.config))
			}
			runner, err := NewRunner(opts...)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			ok := reporter.Run(func(rptr reporter.Reporter) {
				ctx := context.New(rptr)
				if test.setup != nil {
					teardown := test.setup(ctx)
					if teardown != nil {
						rptr.Cleanup(func() {
							teardown(ctx)
						})
					}
				}
				runner.Run(ctx)
			}, reporter.WithWriter(&b))
			if !ok {
				t.Fatalf("scenario failed:\n%s", b.String())
			}
		})
	}
}

func TestRunner_Context_RootDir(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rootDir := t.TempDir()
	scenarioDir := filepath.Join(rootDir, "scenarios")
	if err := os.Mkdir(scenarioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scenarioPath := filepath.Join(scenarioDir, "test.yaml")
	if err := os.WriteFile(scenarioPath, []byte(`
steps:
  - ref: '{{plugins.getRootDir}}'
`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := map[string]struct {
		opts   []func(*Runner) error
		expect string
	}{
		"with config": {
			opts: []func(*Runner) error{
				WithConfig(&schema.Config{
					Root:      rootDir,
					Scenarios: []string{filepath.Join("scenarios", "test.yaml")},
				}),
			},
			expect: rootDir,
		},
		"without config": {
			opts: []func(*Runner) error{
				WithScenarios(scenarioPath),
			},
			expect: wd,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			runner, err := NewRunner(test.opts...)
			if err != nil {
				t.Fatal(err)
			}
			var (
				got string
				b   bytes.Buffer
			)
			ok := reporter.Run(func(rptr reporter.Reporter) {
				ctx := context.New(rptr).WithPlugins(map[string]any{
					"getRootDir": plugin.StepFunc(func(ctx *context.Context, step *schema.Step) *context.Context {
						got = ctx.RootDir()
						return ctx
					}),
				})
				runner.Run(ctx)
			}, reporter.WithWriter(&b))
			if !ok {
				t.Fatalf("scenario failed:\n%s", b.String())
			}
			if got != test.expect {
				t.Errorf("expect %q but got %q", test.expect, got)
			}
		})
	}
}

func TestRunner_MaxParallel(t *testing.T) {
	const (
		maxParallel = 2
		files       = 12
	)
	tests := map[string]struct {
		retry string
	}{
		"without retry": {},
		"with retry": {
			retry: `
retry:
  constant:
    interval: 1ms
    maxRetries: 1
`,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for i := range files {
				path := filepath.Join(dir, fmt.Sprintf("%02d.yaml", i))
				if err := os.WriteFile(path, []byte(test.retry+`
steps:
  - ref: '{{plugins.track}}'
`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runner, err := NewRunner(WithScenarios(dir))
			if err != nil {
				t.Fatal(err)
			}

			var (
				mu      sync.Mutex
				running int
				peak    int
				b       bytes.Buffer
			)
			// There are more scenarios than the limit, so as many as the limit must be in the
			// step at once. A scenario in the step waits for that, which makes a run that
			// starts scenarios one at a time fail without depending on timing; the shared
			// deadline gives up once for every scenario instead of once per scenario.
			deadline := time.Now().Add(10 * time.Second)
			ok := reporter.Run(func(rptr reporter.Reporter) {
				ctx := context.New(rptr).WithPlugins(map[string]any{
					"track": plugin.StepFunc(func(ctx *context.Context, step *schema.Step) *context.Context {
						mu.Lock()
						running++
						peak = max(peak, running)
						mu.Unlock()
						for {
							mu.Lock()
							reached := peak >= maxParallel
							mu.Unlock()
							if reached || time.Now().After(deadline) {
								break
							}
							time.Sleep(time.Millisecond)
						}
						// A step that returns at once could end before the next scenario starts,
						// and an excess of running scenarios would go unnoticed.
						time.Sleep(20 * time.Millisecond)
						mu.Lock()
						running--
						mu.Unlock()
						return ctx
					}),
				})
				runner.Run(ctx)
			}, reporter.WithMaxParallel(maxParallel), reporter.WithWriter(&b))
			if !ok {
				t.Fatalf("scenario failed:\n%s", b.String())
			}
			if peak > maxParallel {
				t.Errorf("%d scenarios ran at the same time, but the maximum is %d", peak, maxParallel)
			}
			if peak < maxParallel {
				t.Errorf("only %d scenarios ran at the same time, but %d can", peak, maxParallel)
			}
		})
	}
}

func TestRunnerFail(t *testing.T) {
	tests := map[string]struct {
		path   string
		yaml   string
		config *schema.Config
		setup  func(*context.Context) func(*context.Context)
		expect string
	}{
		"include invalid yaml": {
			path: filepath.Join("testdata", "use_include_error.yaml"),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
					_, _ = io.Copy(w, r.Body)
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
		},
		"run with yaml": {
			yaml: `invalid: value`,
		},
		"secrets should be masked": {
			config: parseConfig(t, `
schemaVersion: config/v1
vars:
  var1: '{{"VAR1"}}'
secrets:
  sec1: '{{"SEC1"}}'
scenarios:
- testdata/use_secrets_error.yaml
`),
			setup: func(ctx *context.Context) func(*context.Context) {
				mux := http.NewServeMux()
				mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
					defer r.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					if _, err := io.Copy(w, r.Body); err != nil {
						ctx.Reporter().Fatal(err)
					}
				})

				s := httptest.NewServer(mux)
				t.Setenv("TEST_ADDR", s.URL)

				return func(*context.Context) {
					s.Close()
					os.Unsetenv("TEST_ADDR")
				}
			},
			expect: `--- FAIL: testdata/use_secrets_error.yaml (0.00s)
    --- FAIL: testdata/use_secrets_error.yaml//echo (0.00s)
        --- FAIL: testdata/use_secrets_error.yaml//echo/POST_/echo (0.00s)
                request:
                  method: POST
                  url: http://127.0.0.1:12345/echo
                  header:
                    User-Agent:
                    - scenarigo/v1.0.0
                  body:
                    message: VAR1 {{secrets.sec1}} VAR2 {{secrets.sec2}} VAR3 {{secrets.sec3}} var_not_found {{secrets.sec4}}
                response:
                  status: 200 OK
                  statusCode: 200
                  header:
                    Content-Length:
                    - "73"
                    Content-Type:
                    - application/json
                    Date:
                    - Mon, 01 Jan 0001 00:00:00 GMT
                  body:
                    message: VAR1 {{secrets.sec1}} VAR2 {{secrets.sec2}} VAR3 {{secrets.sec3}} var_not_found {{secrets.sec4}}
                elapsed time: 0.000000 sec
                expected "VAR1 {{secrets.sec1}} VAR2 {{secrets.sec2}} VAR3 {{secrets.sec3}} VAR4 SEC4" but got "VAR1 {{secrets.sec1}} VAR2 {{secrets.sec2}} VAR3 {{secrets.sec3}} var_not_found {{secrets.sec4}}"
                      40 |   expect:
                      41 |     code: 200
                      42 |     body:
                    > 43 |       message: 'VAR1 {{secrets.sec1}} VAR2 {{secrets.sec2}} VAR3 {{secrets.sec3}} VAR4 SEC4'
                                          ^
FAIL
FAIL	testdata/use_secrets_error.yaml	0.000s
FAIL
`,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var opts []func(*Runner) error
			if test.path != "" {
				opts = append(opts, WithScenarios(test.path))
			}
			if test.yaml != "" {
				opts = append(opts, WithScenariosFromReader(strings.NewReader(test.yaml)))
			}
			if test.config != nil {
				opts = append(opts, WithConfig(test.config))
			}
			runner, err := NewRunner(opts...)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			ok := reporter.Run(func(rptr reporter.Reporter) {
				ctx := context.New(rptr)
				if test.setup != nil {
					teardown := test.setup(ctx)
					if teardown != nil {
						rptr.Cleanup(func() {
							teardown(ctx)
						})
					}
				}
				runner.Run(ctx)
			}, reporter.WithWriter(&b))
			if ok {
				t.Fatal("expected error but no error")
			}
			if test.expect != "" {
				if got := testutil.ReplaceOutput(b.String()); got != test.expect {
					dmp := diffmatchpatch.New()
					diffs := dmp.DiffMain(test.expect, got, false)
					t.Errorf("stdout differs:\n%s", dmp.DiffPrettyText(diffs))
				}
			}
		})
	}
}

func TestRunner_ScenarioFiles(t *testing.T) {
	scenariosPath := filepath.Join("test", "e2e", "testdata", "scenarios")
	runner, err := NewRunner(WithScenarios(scenariosPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.ScenarioFiles()) == 0 {
		t.Fatal("failed to get scenario files")
	}
}

func TestWithConfig(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	pluginDir := "plugins"
	pluginDirAbs, err := filepath.Abs(pluginDir)
	if err != nil {
		t.Fatal(err)
	}
	colored := true
	tests := map[string]struct {
		config *schema.Config
		expect *Runner
	}{
		"nil": {
			config: nil,
			expect: &Runner{
				rootDir: wd,
			},
		},
		"empty": {
			config: &schema.Config{},
			expect: &Runner{
				scenarioFiles: []string{},
				rootDir:       wd,
			},
		},
		"vars": {
			config: &schema.Config{
				Vars: map[string]any{
					"aaa": "foo",
					"bbb": 123,
				},
			},
			expect: &Runner{
				vars: map[string]any{
					"aaa": "foo",
					"bbb": 123,
				},
				scenarioFiles: []string{},
				rootDir:       wd,
			},
		},
		"root directory": {
			config: &schema.Config{
				Root: "/path/to/directory",
			},
			expect: &Runner{
				scenarioFiles: []string{},
				rootDir:       "/path/to/directory",
			},
		},
		"scenarios": {
			config: &schema.Config{
				Scenarios: []string{"testdata/use_include.yaml"},
			},
			expect: &Runner{
				scenarioFiles: []string{filepath.Join(wd, "testdata/use_include.yaml")},
				rootDir:       wd,
			},
		},
		"plugin directory": {
			config: &schema.Config{
				PluginDirectory: pluginDir,
			},
			expect: &Runner{
				scenarioFiles: []string{},
				pluginDir:     &pluginDirAbs,
				rootDir:       wd,
			},
		},
		"input ytt config": {
			config: &schema.Config{
				Input: schema.InputConfig{
					YAML: schema.YAMLInputConfig{
						YTT: schema.YTTConfig{
							Enabled:      true,
							DefaultFiles: []string{"_ytt_lib"},
						},
					},
				},
			},
			expect: &Runner{
				scenarioFiles: []string{},
				rootDir:       wd,
				inputConfig: schema.InputConfig{
					YAML: schema.YAMLInputConfig{
						YTT: schema.YTTConfig{
							Enabled:      true,
							DefaultFiles: []string{"_ytt_lib"},
						},
					},
				},
			},
		},
		"output colored": {
			config: &schema.Config{
				Output: schema.OutputConfig{
					Colored: &colored,
				},
			},
			expect: &Runner{
				scenarioFiles: []string{},
				rootDir:       wd,
				// colorConfig will be set but we need to check it separately
			},
		},
		"output report": {
			config: &schema.Config{
				Output: schema.OutputConfig{
					Report: schema.ReportConfig{
						JSON: schema.JSONReportConfig{
							Filename: "report.json",
						},
						JUnit: schema.JUnitReportConfig{
							Filename: "report.json",
						},
					},
				},
			},
			expect: &Runner{
				scenarioFiles: []string{},
				reportConfig: schema.ReportConfig{
					JSON: schema.JSONReportConfig{
						Filename: "report.json",
					},
					JUnit: schema.JUnitReportConfig{
						Filename: "report.json",
					},
				},
				rootDir: wd,
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := NewRunner(WithConfig(test.config))
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if diff := cmp.Diff(test.expect, got,
				cmp.AllowUnexported(Runner{}, schema.OrderedMap[string, schema.PluginConfig]{}, schema.ProtocolOptions{}),
				cmp.FilterPath(func(p cmp.Path) bool {
					switch p.String() {
					case "pluginSetup", "pluginTeardown", "colorConfig":
						return true
					}
					return false
				}, cmp.Ignore()),
			); diff != "" {
				t.Errorf("differs (-want +got):\n%s", diff)
			}

			// Check colorConfig separately if test involves color configuration
			if test.config != nil && test.config.Output.Colored != nil {
				expectedColorEnabled := *test.config.Output.Colored
				actualColorEnabled := got.colorConfig.IsEnabled()
				if expectedColorEnabled != actualColorEnabled {
					t.Errorf("colorConfig.IsEnabled() mismatch: expected %t, got %t", expectedColorEnabled, actualColorEnabled)
				}
			}
		})
	}
}

func TestWriteTestReport(t *testing.T) {
	tmp := t.TempDir()
	tests := map[string]struct {
		config schema.ReportConfig
		files  []string
	}{
		"default": {},
		"json": {
			config: schema.ReportConfig{
				JSON: schema.JSONReportConfig{
					Filename: "report.json",
				},
			},
			files: []string{"report.json"},
		},
		"junit": {
			config: schema.ReportConfig{
				JUnit: schema.JUnitReportConfig{
					Filename: "junit.xml",
				},
			},
			files: []string{"junit.xml"},
		},
		"all": {
			config: schema.ReportConfig{
				JSON: schema.JSONReportConfig{
					Filename: "report.json",
				},
				JUnit: schema.JUnitReportConfig{
					Filename: "junit.xml",
				},
			},
			files: []string{"report.json", "junit.xml"},
		},
		"abs file path": {
			config: schema.ReportConfig{
				JSON: schema.JSONReportConfig{
					Filename: filepath.Join(tmp, "report.json"),
				},
				JUnit: schema.JUnitReportConfig{
					Filename: filepath.Join(tmp, "junit.xml"),
				},
			},
			files: []string{
				filepath.Join(tmp, "report.json"),
				filepath.Join(tmp, "junit.xml"),
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			r, err := NewRunner(WithConfig(&schema.Config{
				Output: schema.OutputConfig{
					Report: test.config,
				},
				Root: dir,
			}))
			if err != nil {
				t.Fatalf("failed to create a runner: %s", err)
			}

			var reportErr error
			reporter.Run(func(rptr reporter.Reporter) {
				reportErr = r.CreateTestReport(rptr)
			})
			if reportErr != nil {
				t.Fatalf("failed to create reports: %s", reportErr)
			}

			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("failed to read directory: %s", err)
			}
			filenames := map[string]struct{}{}
			for _, e := range entries {
				filenames[e.Name()] = struct{}{}
			}
			for _, file := range test.files {
				if filepath.IsAbs(file) {
					if _, err := os.Stat(file); err != nil {
						t.Error(err)
					}
					continue
				}
				if _, ok := filenames[file]; !ok {
					t.Errorf("%q not found", file)
				} else {
					delete(filenames, file)
				}
			}
			for name := range filenames {
				t.Errorf("unexpected file %q created", name)
			}
		})
	}
}

func TestRunner_Dump(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("success", func(t *testing.T) {
		tests := map[string]struct {
			config *schema.Config
			expect string
		}{
			"empty scenarios": {
				config: &schema.Config{
					Input: schema.InputConfig{
						YAML: schema.YAMLInputConfig{
							YTT: schema.YTTConfig{
								Enabled: true,
							},
						},
					},
				},
			},
			"enable ytt integration": {
				config: &schema.Config{
					Scenarios: []string{"testdata/ytt.yaml"},
					Input: schema.InputConfig{
						YAML: schema.YAMLInputConfig{
							YTT: schema.YTTConfig{
								Enabled: true,
							},
						},
					},
				},
				expect: `schemaVersion: scenario/v1
title: echo
vars:
  message: hello
steps:
- title: POST /say
  protocol: http
  request:
    body:
      message: "{{vars.message}}"
  expect:
    body:
      message: "{{request.body.message}}"
`,
			},
			"disable ytt integration": {
				config: &schema.Config{
					Scenarios: []string{"testdata/ytt.yaml"},
					Input: schema.InputConfig{
						YAML: schema.YAMLInputConfig{
							YTT: schema.YTTConfig{
								Enabled: false,
							},
						},
					},
				},
				expect: `schemaVersion: scenario/v1
title: echo
vars:
  message: null
steps:
- title: POST /say
  protocol: http
  request:
    body:
      message: "{{vars.message}}"
  expect:
    body:
      message: "{{request.body.message}}"
`,
			},
			"invalid but disable ytt integration": {
				config: &schema.Config{
					Scenarios: []string{"testdata/ytt_invalid.yaml"},
					Input: schema.InputConfig{
						YAML: schema.YAMLInputConfig{
							YTT: schema.YTTConfig{
								Enabled: false,
							},
						},
					},
				},
				expect: `schemaVersion: scenario/v1
title: echo
vars:
  message: null
steps:
- title: POST /say
  protocol: http
  request:
    body:
      message: "{{vars.message}}"
  expect:
    body:
      message: "{{request.body.message}}"
`,
			},
		}
		for name, test := range tests {
			t.Run(name, func(t *testing.T) {
				r, err := NewRunner(WithConfig(test.config))
				if err != nil {
					t.Fatalf("failed to create a runner: %s", err)
				}

				var b bytes.Buffer
				if err := r.Dump(gocontext.Background(), &b); err != nil {
					t.Fatalf("failed to dump: %s", err)
				}

				if got, expect := b.String(), test.expect; got != expect {
					dmp := diffmatchpatch.New()
					diffs := dmp.DiffMain(expect, got, false)
					t.Errorf("stdout differs:\n%s", dmp.DiffPrettyText(diffs))
				}
			})
		}
	})
	t.Run("failure", func(t *testing.T) {
		tests := map[string]struct {
			config *schema.Config
			expect string
		}{
			"invalid": {
				config: &schema.Config{
					Scenarios: []string{"testdata/ytt_invalid.yaml"},
					Input: schema.InputConfig{
						YAML: schema.YAMLInputConfig{
							YTT: schema.YTTConfig{
								Enabled: true,
							},
						},
					},
				},
				expect: fmt.Sprintf(`failed to load scenarios: ytt failed:
- undefined: msg
    %s/testdata/ytt_invalid.yaml:4 |   message: #@ msg`, wd),
			},
		}
		for name, test := range tests {
			t.Run(name, func(t *testing.T) {
				r, err := NewRunner(WithConfig(test.config))
				if err != nil {
					t.Fatalf("failed to create a runner: %s", err)
				}

				err = r.Dump(gocontext.Background(), io.Discard)
				if err == nil {
					t.Fatal("no error")
				}

				lines := strings.Split(err.Error(), "\n")
				for i, l := range lines {
					lines[i] = strings.TrimSuffix(l, " ")
				}
				if got, expect := strings.Join(lines, "\n"), test.expect; got != expect {
					dmp := diffmatchpatch.New()
					diffs := dmp.DiffMain(expect, got, false)
					t.Errorf("error differs:\n%s", dmp.DiffPrettyText(diffs))
				}
			})
		}
	})
}

func parseConfig(t *testing.T, s string) *schema.Config {
	t.Helper()
	cfg, err := schema.LoadConfigFromReader(strings.NewReader(s), "")
	if err != nil {
		t.Fatalf("failed to parse config: %s", err)
	}
	return cfg
}
