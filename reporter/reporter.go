// Package reporter provides test result reporters.
// It is intended to be used in scenarigo.
package reporter

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/cenkalti/backoff/v4"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/scenarigo/scenarigo/color"
)

// teardownFunc represents a named teardown function.
type teardownFunc struct {
	name string
	f    func(r Reporter)
}

// cleanupFunc represents an unnamed cleanup function.
type cleanupFunc func()

// A Reporter is something that can be used to report test results.
type Reporter interface {
	Name() string
	Fail()
	Failed() bool
	FailNow()
	Print(args ...any)
	Printf(format string, args ...any)
	Log(args ...any)
	Logf(format string, args ...any)
	Error(args ...any)
	Errorf(format string, args ...any)
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Skip(args ...any)
	Skipf(format string, args ...any)
	SkipNow()
	Skipped() bool
	Parallel()
	Run(name string, f func(r Reporter)) bool
	Teardown(name string, f func(r Reporter))
	Cleanup(f func())
	// Span returns the node span. Retry attempts share the span of the node they
	// retry. The result is never nil; without tracing it is a no-op span.
	Span() trace.Span

	runWithRetry(string, func(t Reporter), RetryPolicy, runOptions) bool
	setNoFailurePropagation()
	setLogReplacer(LogReplacer)

	// for tracing
	setNodeKind(NodeKind)
	setScenarioIndex(int)
	setStepIndex(int)
	setSpanAttributes(...attribute.KeyValue)

	// for test reports
	getName() string
	getDuration() time.Duration
	getLogs() *logRecorder
	getChildren() []Reporter
	isRoot() bool
	getRunID() string
	getNodeKind() NodeKind
	getScenarioIndex() *int
	getStepIndex() *int
	getTraceID() string
	getSpanID() string

	// for test summary
	printTestSummary()
}

// Run runs f with new Reporter which applied opts.
// It reports whether f succeeded.
func Run(f func(r Reporter), opts ...Option) bool {
	ctx := newTestContext(opts...)

	var stopCapture func() (string, error)
	if !ctx.skipStdoutCapture {
		var err error
		stopCapture, err = globalStdoutCapturer.start()
		if err != nil {
			panic(fmt.Sprintf("failed to start stdout capture: %v", err))
		}
	}

	var r *reporter
	defer func() {
		if stopCapture == nil {
			return
		}

		captured, stopErr := stopCapture()
		if stopErr != nil {
			panic(fmt.Sprintf("failed to stop stdout capture: %v", stopErr))
		}
		if r != nil && strings.TrimSpace(captured) != "" {
			printCapturedStdoutWarning(r, captured)
		}
	}()

	r = runWithTestContext(f, ctx)
	ctx.shutdownTracerProvider()

	// print global errors (e.g., invalid config)
	if (r.Failed() && !r.noFailurePropagation) || r.context.verbose {
		c := r.passColor()
		if r.Failed() {
			c = r.failColor()
		} else if r.Skipped() {
			c = r.skipColor()
		}
		for _, l := range r.logs.all() {
			r.context.printf("%s\n", c.Sprint(l))
		}
	}

	r.printTestSummary()
	return !r.Failed()
}

func run(f func(r Reporter), opts ...Option) *reporter {
	ctx := newTestContext(opts...)
	return runWithTestContext(f, ctx)
}

func runWithTestContext(f func(r Reporter), ctx *testContext) *reporter {
	r := newReporter()
	r.context = ctx
	go r.run(f)
	<-r.done
	return r
}

// TODO: Add internal logger.
func printCapturedStdoutWarning(r *reporter, captured string) {
	r.context.printf("\n%s: %s\n%s", r.context.colorConfig.Yellow().Sprint("WARN"), "detected output written directly to os.Stdout. Please use ctx.Reporter().Print() for logging to keep test output stable.\nCaptured os.Stdout output:", captured)
}

// NoFailurePropagation prevents propagation of the failure to the parent.
func NoFailurePropagation(r Reporter) {
	r.setNoFailurePropagation()
}

// SetLogReplacer sets a replacer to modify log outputs.
func SetLogReplacer(r Reporter, rep LogReplacer) {
	r.setLogReplacer(rep)
}

// reporter is an implementation of Reporter that
// records its mutations for later inspection in tests.
type reporter struct {
	m                sync.Mutex
	context          *testContext
	parent           *reporter
	name             string
	goTestName       string
	depth            int // Nesting depth of test.
	failed           int32
	skipped          int32
	isParallel       bool
	logs             *logRecorder
	durationMeasurer testDurationMeasurer
	children         []*reporter
	teardowns        []teardownFunc
	cleanups         []cleanupFunc
	inCleanup        bool // Flag to indicate if cleanup is running

	barrier chan bool // To signal parallel subtests they may start.
	done    chan bool // To signal a test is done.

	testing              bool
	retryPolicy          RetryPolicy
	retry                *retryState // guarded by m
	retryable            bool
	noFailurePropagation bool

	// tracing
	span          trace.Span
	newTrace      bool // start a new trace instead of joining the parent's
	remote        bool // restored from a WASM guest: never starts a span
	runID         string
	nodeKind      NodeKind
	scenarioIndex *int
	stepIndex     *int
}

// retryState is a built RetryPolicy.
type retryState struct {
	// ctx ends the wait between two attempts.
	ctx     context.Context
	cancel  func()
	backOff backoff.BackOff
	// counting is set once an attempt has failed, that is, once backOff holds a retry count.
	counting bool
	// restartErr is the error of the Build call that should have replaced this state.
	restartErr error
}

func newRetryState(p RetryPolicy) (*retryState, error) {
	ctx, cancel, b, err := p.Build(context.Background())
	if err != nil {
		return nil, err
	}
	b.Reset()
	// The context inside the BackOff comes first because backoff.RetryNotifyWithData,
	// which ran the retries before, used that one. A BackOff without a context falls back
	// to the context that Build returns.
	if bc, ok := b.(backoff.BackOffContext); ok {
		ctx = bc.Context()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &retryState{ctx: ctx, cancel: cancel, backOff: b}, nil
}

// runOptions carries per-node settings that the public Run API cannot express.
type runOptions struct {
	newTrace bool
}

func newReporter() *reporter {
	return &reporter{
		logs:             &logRecorder{},
		durationMeasurer: &durationMeasurer{},
		barrier:          make(chan bool),
		done:             make(chan bool),
	}
}

// Name returns the name of the running test.
func (r *reporter) Name() string {
	return r.goTestName
}

// Fail marks the function as having failed but continues execution.
func (r *reporter) Fail() {
	if r.parent != nil && !r.retryable && !r.noFailurePropagation {
		r.parent.Fail()
	}
	atomic.StoreInt32(&r.failed, 1)
}

// Failed reports whether the function has failed.
func (r *reporter) Failed() bool {
	return atomic.LoadInt32(&r.failed) > 0
}

// FailNow marks the function as having failed and stops its execution
// by calling runtime.Goexit (which then runs all deferred calls in the
// current goroutine).
func (r *reporter) FailNow() {
	r.Fail()
	runtime.Goexit()
}

// Print always writes to the output, regardless of test result or verbosity.
func (r *reporter) Print(args ...any) {
	r.logs.print(fmt.Sprint(args...)) //nolint:forbidigo
}

// Printf always writes to the output, regardless of test result or verbosity.
// It formats its arguments according to the format, analogous to fmt.Printf.
func (r *reporter) Printf(format string, args ...any) {
	r.logs.print(fmt.Sprintf(format, args...)) //nolint:forbidigo
}

// Log formats its arguments using default formatting, analogous to fmt.Print,
// and records the text in the log.
// The text will be printed only if the test fails or the --verbose flag is set.
func (r *reporter) Log(args ...any) {
	r.logs.log(fmt.Sprint(args...))
}

// Logf formats its arguments according to the format, analogous to fmt.Printf, and
// records the text in the log.
// The text will be printed only if the test fails or the --verbose flag is set.
func (r *reporter) Logf(format string, args ...any) {
	r.logs.log(fmt.Sprintf(format, args...))
}

// Error is equivalent to Log followed by Fail.
func (r *reporter) Error(args ...any) {
	r.Fail()
	r.logs.error(fmt.Sprint(args...))
}

// Errorf is equivalent to Logf followed by Fail.
func (r *reporter) Errorf(format string, args ...any) {
	r.Fail()
	r.logs.error(fmt.Sprintf(format, args...))
}

// Fatal is equivalent to Log followed by FailNow.
func (r *reporter) Fatal(args ...any) {
	r.Error(args...)
	runtime.Goexit()
}

// Fatalf is equivalent to Logf followed by FailNow.
func (r *reporter) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	runtime.Goexit()
}

// Skip is equivalent to Log followed by SkipNow.
func (r *reporter) Skip(args ...any) {
	r.logs.skip(fmt.Sprint(args...))
	r.SkipNow()
}

// Skipf is equivalent to Logf followed by SkipNow.
func (r *reporter) Skipf(format string, args ...any) {
	r.logs.skip(fmt.Sprintf(format, args...))
	r.SkipNow()
}

// Skipped reports whether the test was skipped.
func (r *reporter) Skipped() bool {
	return atomic.LoadInt32(&r.skipped) > 0
}

// SkipNow marks the test as having been skipped and stops its execution
// by calling runtime.Goexit.
func (r *reporter) SkipNow() {
	atomic.StoreInt32(&r.skipped, 1)
	runtime.Goexit()
}

// Parallel signals that this test is to be run in parallel with (and only with)
// other parallel tests.
func (r *reporter) Parallel() {
	r.m.Lock()
	if r.isParallel {
		r.m.Unlock()
		if r.retryPolicy != nil {
			return
		}
		panic("reporter: Reporter.Parallel called multiple times")
	}
	r.isParallel = true
	r.durationMeasurer.stop()
	defer r.durationMeasurer.start()
	r.m.Unlock()

	// Retry attempts can not be executed in parallel.
	if r.retryable {
		r.parent.Parallel()
		return
	}

	if r.context.verbose {
		r.context.printf("=== PAUSE %s\n", r.goTestName)
	}
	r.done <- true     // Release calling test.
	<-r.parent.barrier // Wait for the parent test to complete.
	r.context.waitParallel()
	if r.retryPolicy != nil {
		r.restartRetry()
	}

	if r.context.verbose {
		r.context.printf("=== CONT  %s\n", r.goTestName)
	}
}

func (r *reporter) printTestSummary() {
	if !r.context.enabledTestSummary {
		return
	}
	_, _ = r.context.print(r.context.testSummary.String(r.context.colorConfig)) //nolint:forbidigo
}

func (r *reporter) appendChildren(children ...*reporter) {
	r.m.Lock()
	r.children = append(r.children, children...)
	r.m.Unlock()
}

// rewrite rewrites a subname to having only printable characters and no white space.
func rewrite(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b = append(b, '_')
		case !strconv.IsPrint(r):
			s := strconv.QuoteRune(r)
			b = append(b, s[1:len(s)-1]...)
		default:
			b = append(b, string(r)...)
		}
	}
	return string(b)
}

func (r *reporter) isRoot() bool {
	return r.depth == 0
}

// Run runs f as a subtest of r called name.
// It runs f in a separate goroutine and blocks until f returns or calls r.Parallel to become a parallel test.
// Run reports whether f succeeded (or at least did not fail before calling r.Parallel).
//
// Run may be called simultaneously from multiple goroutines,
// but all such calls must return before the outer test function for r returns.
func (r *reporter) Run(name string, f func(t Reporter)) bool {
	if r.inCleanup {
		panic("reporter: Run called during cleanup")
	}
	return r.runWithRetry(name, f, nil, runOptions{})
}

func (r *reporter) runWithRetry(name string, f func(t Reporter), policy RetryPolicy, opts runOptions) bool {
	if !r.context.matcher.match(r.goTestName, rewrite(name)) {
		return true
	}
	child := r.spawn(name)
	child.retryPolicy = policy
	child.newTrace = opts.newTrace
	if r.context.verbose {
		r.context.printf("=== RUN   %s\n", child.goTestName)
	}
	go child.run(f)
	<-child.done
	r.appendChildren(child)
	if r.isRoot() {
		// Only print report immediately for non-parallel tests
		// Parallel tests will be printed when the parent test completes
		if !child.isParallel {
			printReport(child)
			child.context.testSummary.append(name, child)
		}
	}
	return !child.Failed()
}

func (r *reporter) spawn(name string) *reporter {
	goTestName := rewrite(name)
	if r.goTestName != "" {
		goTestName = fmt.Sprintf("%s/%s", r.goTestName, goTestName)
	}
	child := newReporter()
	child.context = r.context
	child.parent = r
	child.name = name
	child.goTestName = goTestName
	child.depth = r.depth + 1
	child.logs = r.logs.spawn()
	child.durationMeasurer = r.durationMeasurer.spawn()
	child.testing = r.testing
	child.remote = r.remote // guest-side nodes never start spans
	return child
}

func (r *reporter) run(f func(r Reporter)) {
	stop := r.start()
	defer stop()

	if r.retryPolicy == nil {
		r.runFunc(f)
	} else {
		first, err := newRetryState(r.retryPolicy)
		if err != nil {
			r.Fatalf("invalid retry policy: %s", err)
		}
		r.m.Lock()
		r.retry = first
		r.m.Unlock()
		defer func() {
			r.currentRetry().cancel()
		}()
		// Not backoff.RetryNotifyWithData: it reads the BackOff and its context once,
		// so it would not see the policy that Parallel builds again.
		var retried bool
		var child *reporter
		for attempt := 1; ; attempt++ {
			child = r.spawn("retryable")
			child.name = r.name
			child.goTestName = r.goTestName
			child.depth = r.depth
			child.retryable = true
			// Children never run in parallel.
			// See Parallel().
			go child.run(f)
			<-child.done
			if !child.Failed() {
				break
			}
			state, restartErr := r.retryAfterFailure()
			if restartErr != nil {
				r.Errorf("invalid retry policy: %s", restartErr)
				break
			}
			d := state.backOff.NextBackOff()
			if d == backoff.Stop {
				break
			}
			retried = true
			r.recordRetry(attempt)
			r.Logf("retry after %s", d)
			if !sleepContext(state.ctx, d) {
				break
			}
		}
		r.noFailurePropagation = child.noFailurePropagation
		if retried && child.Failed() {
			r.Error("retry limit exceeded")
		}
		r.logs.append(child.logs)
		r.appendChildren(child.children...)
		if child.Failed() {
			r.FailNow()
		}
		if child.Skipped() {
			r.SkipNow()
		}
	}
}

func (r *reporter) currentRetry() *retryState {
	r.m.Lock()
	defer r.m.Unlock()
	return r.retry
}

// retryAfterFailure returns the state that decides whether the node is retried,
// and the error of a restart that failed. From this call on, restartRetry keeps the state.
func (r *reporter) retryAfterFailure() (*retryState, error) {
	r.m.Lock()
	defer r.m.Unlock()
	r.retry.counting = true
	return r.retry, r.retry.restartErr
}

// restartRetry builds the retry policy again when the node gets its parallel slot,
// so that the wait for the slot does not count against maxElapsedTime:
// Build starts that clock, and the deadline it sets cannot be moved afterwards.
// A state that has counted a failed attempt is kept, because a new one would also forget
// the retries used so far. So a node whose first attempt fails before it calls Parallel
// keeps the clock that it started with.
func (r *reporter) restartRetry() {
	r.m.Lock()
	counting := r.retry.counting
	r.m.Unlock()
	if counting {
		return
	}
	// Not under the lock: Build is code of the policy.
	state, err := newRetryState(r.retryPolicy)

	var unused *retryState
	r.m.Lock()
	current := r.retry
	switch {
	case current.counting:
		// An attempt failed while Build ran, so Parallel was not called from
		// the goroutine of that attempt.
		unused = state
	case err != nil:
		current.restartErr = err
	default:
		r.retry = state
		unused = current
	}
	r.m.Unlock()
	if unused != nil {
		unused.cancel()
	}
}

// sleepContext waits for d. It returns false if ctx is done by then.
func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		// When both are ready, select takes either.
		return ctx.Err() == nil
	}
}

func (r *reporter) runFunc(f func(Reporter)) {
	var finished bool
	defer func() {
		err := recover()
		if !finished && err == nil {
			err = errors.New("test executed panic(nil) or runtime.Goexit")
		}
		if err != nil {
			if !r.Failed() && !r.Skipped() {
				r.Error(err)
				r.Error(string(debug.Stack()))
			}
		}
	}()
	f(r)
	finished = true
}

func (r *reporter) start() func() {
	r.durationMeasurer.start()
	r.startSpan()
	return func() {
		r.durationMeasurer.stop()
		err := recover()
		if err != nil {
			if !r.Failed() && !r.Skipped() {
				r.Error(err)
				r.Error(string(debug.Stack()))
			}
		}

		// Collect subtests which are running parallel (only original subtests, not teardowns).
		subtests := make([]<-chan bool, 0, len(r.children))
		// No need to wait for retry attempts.
		// They never run in parallel.
		if r.retryPolicy == nil {
			for _, child := range r.children {
				if child.isParallel {
					done := make(chan bool)
					go func() {
						<-child.done
						// Print reports for parallel subtests after they complete
						if r.isRoot() {
							if child.isParallel {
								printReport(child)
								child.context.testSummary.append(child.name, child)
							}
						}
						close(done)
					}()
					subtests = append(subtests, done)
				}
			}
		}

		// A node holds a count of the parallel limit whenever its own code runs: its function,
		// its teardowns and its cleanups. The node that acquired the count in Parallel ends
		// without it. Every other node (a sequential node, or a retry attempt, which hands
		// Parallel to its parent) runs inside a count that it did not acquire and must end
		// holding that count.
		ownsCount := r.isParallel && !r.retryable
		holdsCount := true
		if len(subtests) > 0 {
			// Run parallel subtests.
			// Decrease the running count for this test.
			r.context.release()
			// Release the parallel subtests.
			close(r.barrier)
			// Wait for subtests to complete.
			for _, done := range subtests {
				<-done
			}
			holdsCount = false
			// A node that owns its count and has nothing left to run does not take one back:
			// it would wait behind every queued test only to give it back at once.
			if !ownsCount || len(r.teardowns) > 0 || len(r.cleanups) > 0 {
				r.context.waitParallel()
				holdsCount = true
			}
		}

		// Run teardown functions in reverse order (LIFO) as subtests.
		// Each teardown runs as a normal subtest and can contain parallel subtests.
		for i := len(r.teardowns) - 1; i >= 0; i-- {
			teardown := r.teardowns[i]
			func() {
				defer func() {
					if teardownErr := recover(); teardownErr != nil {
						r.Errorf("panic in teardown: %v\n%s", teardownErr, debug.Stack())
					}
				}()
				// Run teardown as a subtest using the existing Run method
				r.Run(teardown.name, teardown.f)
			}()
		}

		// Run cleanup functions in reverse order (LIFO) directly without subtests.
		if len(r.cleanups) > 0 {
			r.inCleanup = true
			for i := len(r.cleanups) - 1; i >= 0; i-- {
				cleanup := r.cleanups[i]
				func() {
					defer func() {
						if cleanupErr := recover(); cleanupErr != nil {
							r.Errorf("panic in cleanup: %v\n%s", cleanupErr, debug.Stack())
						}
					}()
					cleanup()
				}()
			}
			r.inCleanup = false
		}

		if ownsCount && holdsCount {
			r.context.release()
		}
		r.endSpan()
		r.done <- true
	}
}

func printReport(r *reporter) {
	results := collectOutput(r)
	var sb strings.Builder
	for _, r := range results {
		sb.WriteString(r)
		sb.WriteString("\n")
	}
	if r.Failed() && !r.testing {
		sb.WriteString(r.failColor().Sprintln("FAIL"))
	}
	r.context.print(sb.String()) //nolint:forbidigo
}

func collectOutput(r *reporter) []string {
	var results []string
	// For parallel tests, always show logs in verbose mode, regardless of failure status
	shouldShowLogs := (r.Failed() && !r.noFailurePropagation) || r.context.verbose
	prefix := strings.Repeat("    ", r.depth-1)
	if shouldShowLogs {
		for _, l := range r.logs.all() {
			padding := fmt.Sprintf("%s    ", prefix)
			results = append(results, pad(l, padding))
		}
	} else {
		// Print() messages should be shown at all times.
		logs := r.logs.printLogs()
		if len(logs) > 0 {
			for _, l := range logs {
				padding := fmt.Sprintf("%s    ", prefix)
				results = append(results, pad(l, padding))
			}
		}
	}
	for _, child := range r.children {
		results = append(results, collectOutput(child)...)
	}
	if shouldShowLogs || len(results) > 0 {
		results = append([]string{r.buildStatusLine(prefix)}, results...)
	}
	if r.depth == 1 && !r.testing {
		if r.Failed() {
			results = append(results,
				//nolint:dupword
				r.failColor().Sprintf("FAIL\nFAIL\t%s\t%.3fs", r.goTestName, r.durationMeasurer.getDuration().Seconds()),
			)
		} else {
			if r.context.verbose {
				results = append(results, r.passColor().Sprint("PASS"))
			}
			results = append(results,
				r.passColor().Sprintf("ok  \t%s\t%.3fs", r.goTestName, r.durationMeasurer.getDuration().Seconds()),
			)
		}
	}
	return results
}

func (r *reporter) buildStatusLine(prefix string) string {
	status := "PASS"
	c := r.passColor()
	if r.Failed() {
		status = "FAIL"
		c = r.failColor()
	} else if r.Skipped() {
		status = "SKIP"
		c = r.skipColor()
	}
	return c.Sprintf("%s--- %s: %s (%.2fs)", prefix, status, r.goTestName, r.durationMeasurer.getDuration().Seconds())
}

func pad(s string, padding string) string {
	s = strings.Trim(s, "\n")
	indent := strings.Repeat(" ", 4)
	var b strings.Builder
	for i, l := range strings.Split(s, "\n") {
		if i == 0 {
			b.WriteString(indent)
		} else {
			b.WriteString("\n" + indent)
		}
		b.WriteString(padding)
		b.WriteString(l)
	}
	return b.String()
}

func (r *reporter) setNoFailurePropagation() {
	r.noFailurePropagation = true
}

func (r *reporter) setLogReplacer(rep LogReplacer) {
	r.logs.setReplacer(rep)
}

func (r *reporter) getName() string {
	return r.name
}

func (r *reporter) getDuration() time.Duration {
	return r.durationMeasurer.getDuration()
}

func (r *reporter) getLogs() *logRecorder {
	return r.logs
}

func (r *reporter) getChildren() []Reporter {
	children := make([]Reporter, len(r.children))
	for i, child := range r.children {
		children[i] = child
	}
	return children
}

func (r *reporter) passColor() *color.Color {
	return r.context.colorConfig.Green()
}

func (r *reporter) failColor() *color.Color {
	return r.context.colorConfig.Red()
}

func (r *reporter) skipColor() *color.Color {
	return r.context.colorConfig.Yellow()
}

// Teardown registers a named function to be called when all parallel subtests complete.
// The teardown functions are called in reverse order of registration (LIFO) as subtests.
func (r *reporter) Teardown(name string, f func(r Reporter)) {
	r.m.Lock()
	defer r.m.Unlock()
	r.teardowns = append(r.teardowns, teardownFunc{name: name, f: f})
}

// Cleanup registers a function to be called when the test completes.
// This is similar to testing.T.Cleanup() in Go's standard testing package.
// The cleanup functions are called in reverse order of registration (LIFO).
func (r *reporter) Cleanup(f func()) {
	r.m.Lock()
	defer r.m.Unlock()
	r.cleanups = append(r.cleanups, cleanupFunc(f))
}
