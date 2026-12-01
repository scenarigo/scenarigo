package scenarigo

import (
	gocontext "context"
	"fmt"
	"path/filepath"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/scenarigo/scenarigo/context"
	"github.com/scenarigo/scenarigo/errors"
	"github.com/scenarigo/scenarigo/internal/protocolmeta"
	"github.com/scenarigo/scenarigo/plugin"
	"github.com/scenarigo/scenarigo/reporter"
	"github.com/scenarigo/scenarigo/schema"
)

// RunScenario runs a test scenario s.
//
//nolint:cyclop
func RunScenario(ctx *context.Context, s *schema.Scenario) *context.Context {
	steps := context.NewSteps()
	ctx = ctx.WithSteps(steps)
	ctx = ctx.WithScenarioFilepath(s.Filepath())
	ctx = ctx.WithScenarioTitle(s.Title)
	// An included scenario starts a fresh step layer; its steps set their own.
	ctx = ctx.WithoutStep()
	if idx, ok := s.Index(); ok {
		ctx = ctx.WithScenarioIndex(idx)
		reporter.SetScenarioIndex(ctx.Reporter(), idx)
	}
	ctx = ctx.EnsureRootScenario()
	scenarioAttrs := []attribute.KeyValue{protocolmeta.AttrFilepath.String(ctx.NormalizedScenarioFilepath())}
	if s.Title != "" {
		scenarioAttrs = append(scenarioAttrs, protocolmeta.AttrScenarioTitle.String(s.Title))
	}
	reporter.SetSpanAttributes(ctx.Reporter(), scenarioAttrs...)

	var setups setupFuncList
	if s.Plugins != nil {
		ctx, setups = openPlugins(ctx, s)
	}

	if s.Vars != nil {
		vars, err := ctx.ExecuteTemplate(s.Vars)
		if err != nil {
			ctx.Reporter().Fatalf(
				"invalid vars: %s",
				errors.WithNodeAndColored(
					errors.WithPath(err, "vars"),
					ctx.Node(),
					ctx.ColorConfig().IsEnabled(),
				),
			)
		}
		ctx = ctx.WithVars(vars)
	}
	if s.Secrets != nil {
		secrets, err := ctx.ExecuteTemplate(s.Secrets)
		if err != nil {
			ctx.Reporter().Fatalf(
				"invalid secrets: %s",
				errors.WithNodeAndColored(
					errors.WithPath(err, "secrets"),
					ctx.Node(),
					ctx.ColorConfig().IsEnabled(),
				),
			)
		}
		ctx = ctx.WithSecrets(secrets)
	}

	ctx, teardown := setups.setup(ctx)
	if ctx.Reporter().Failed() {
		if teardown != nil {
			teardown(ctx)
		}
		return ctx
	}

	scnCtx := ctx
	var failed bool
	for idx, step := range s.Steps {
		var stepCtx *context.Context
		var attempts int
		ok := context.RunWithRetry(scnCtx.WithStepIndex(idx).WithStepName(step.Title), step.Title, func(ctx *context.Context) {
			stepCtx = ctx
			attempts++
			reporter.SetNodeKind(ctx.Reporter(), reporter.NodeKindStep)
			reporter.SetStepIndex(ctx.Reporter(), idx)
			if step.Title != "" {
				reporter.SetSpanAttributes(ctx.Reporter(), protocolmeta.AttrStepName.String(step.Title))
			}

			if attempts > 1 {
				// reset templates
				if err := step.Reset(); err != nil {
					stepCtx.Reporter().Fatal(
						errors.WithNodeAndColored(
							errors.WithPath(
								err,
								fmt.Sprintf("steps[%d]", idx),
							),
							stepCtx.Node(),
							stepCtx.ColorConfig().IsEnabled(),
						),
					)
				}
			}

			// following steps are skipped if the previous step failed
			if failed {
				stepCtx.Reporter().SkipNow()
			}
			if run, err := executeIf(ctx, step.If); err != nil {
				stepCtx.Reporter().Fatal(
					errors.WithNodeAndColored(
						errors.WithPath(
							err,
							fmt.Sprintf("steps[%d].if", idx),
						),
						stepCtx.Node(),
						stepCtx.ColorConfig().IsEnabled(),
					),
				)
			} else if !run {
				stepCtx.Reporter().SkipNow()
			}

			if step.ContinueOnError {
				reporter.NoFailurePropagation(stepCtx.Reporter())
			}

			if step.Timeout != nil && *step.Timeout > 0 {
				reqCtx, cancel := gocontext.WithTimeout(stepCtx.RequestContext(), time.Duration(*step.Timeout))
				defer cancel()
				stepCtx = stepCtx.WithRequestContext(reqCtx)
			}

			stepCtx = runStepWithTimeout(stepCtx, s, step, idx)

			// bind values to the scenario context for enable to access from following steps
			if step.Bind.Vars != nil {
				vars, err := stepCtx.ExecuteTemplate(step.Bind.Vars)
				if err != nil {
					stepCtx.Reporter().Fatal(
						errors.WithNodeAndColored(
							errors.WrapPath(
								err,
								fmt.Sprintf("steps[%d].bind.vars", idx),
								"invalid bind",
							),
							stepCtx.Node(),
							stepCtx.ColorConfig().IsEnabled(),
						),
					)
				}
				scnCtx = scnCtx.WithVars(vars)
			}
			if step.Bind.Secrets != nil {
				secrets, err := stepCtx.ExecuteTemplate(step.Bind.Secrets)
				if err != nil {
					stepCtx.Reporter().Fatal(
						errors.WithNodeAndColored(
							errors.WrapPath(
								err,
								fmt.Sprintf("steps[%d].bind.secrets", idx),
								"invalid bind",
							),
							stepCtx.Node(),
							stepCtx.ColorConfig().IsEnabled(),
						),
					)
				}
				scnCtx = scnCtx.WithSecrets(secrets)
				reporter.SetLogReplacer(stepCtx.Reporter(), scnCtx.Secrets())
			}
		}, retryPolicy(step.Retry))
		if !ok && !step.ContinueOnError {
			failed = true
		}
		if stepCtx == nil {
			continue
		}
		if step.ID != "" {
			steps.Add(step.ID, &context.Step{ //nolint:exhaustruct
				Result: reporter.TestResultString(stepCtx.Reporter()),
			})
		}
	}

	if teardown != nil {
		teardown(scnCtx)
	}

	return scnCtx
}

// retryPolicy converts p to a reporter.RetryPolicy. It does not return p as it is,
// because a nil p in an interface is not a nil interface, and the reporter
// runs every node whose policy is not a nil interface through the retry path.
func retryPolicy(p *schema.RetryPolicy) reporter.RetryPolicy {
	if p == nil {
		return nil
	}
	return p
}

func openPlugins(ctx *context.Context, s *schema.Scenario) (*context.Context, setupFuncList) {
	var setups setupFuncList
	plugs := map[string]any{}
	for name, path := range s.Plugins {
		if root := ctx.PluginDir(); root != "" {
			path = filepath.Join(root, path)
		}
		p, err := plugin.Open(path)
		if err != nil {
			ctx.Reporter().Fatalf(
				"failed to open plugin: %s",
				errors.WithNodeAndColored(
					errors.WithPath(err, fmt.Sprintf("plugins.'%s'", name)),
					ctx.Node(),
					ctx.ColorConfig().IsEnabled(),
				),
			)
		}
		plugs[name] = p
		if setup := p.GetSetupEachScenario(); setup != nil {
			setups = append(setups, setupFunc{
				name: name,
				f:    setup,
			})
		}
	}
	ctx = ctx.WithPlugins(plugs)
	return ctx, setups
}

func executeIf(ctx *context.Context, expr string) (bool, error) {
	if expr == "" {
		return true, nil
	}
	v, err := ctx.ExecuteTemplate(expr)
	if err != nil {
		return false, fmt.Errorf("failed to execute: %w", err)
	}
	run, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("must be bool but got %T", v)
	}
	return run, nil
}

func runStepWithTimeout(ctx *context.Context, scenario *schema.Scenario, step *schema.Step, idx int) *context.Context {
	done := make(chan *context.Context)
	go func() {
		var finished bool
		defer func() {
			if !finished {
				done <- ctx
			}
		}()
		done <- runStep(ctx, scenario, step, idx)
		finished = true
	}()
	select {
	case ctx = <-done:
	case <-ctx.RequestContext().Done():
		ctx.Reporter().Error(
			errors.WithNodeAndColored(
				errors.ErrorPath(
					fmt.Sprintf("steps[%d].timeout", idx),
					"timeout exceeded",
				),
				ctx.Node(),
				ctx.ColorConfig().IsEnabled(),
			),
		)
		// wait for the result context for a little
		limit := 10 * time.Second
		if step.PostTimeoutWaitingLimit != nil {
			limit = time.Duration(*step.PostTimeoutWaitingLimit)
		}
		select {
		case ctx = <-done:
		case <-time.After(limit):
			go func() { <-done }()
			ctx.Reporter().Fatalf("step hasn't finished in %s despite the context canceled", limit)
		}
	}
	if ctx.Reporter().Failed() {
		ctx.Reporter().FailNow()
	}
	return ctx
}
