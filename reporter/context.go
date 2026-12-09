package reporter

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"go.opentelemetry.io/otel/trace"

	"github.com/scenarigo/scenarigo/color"
)

// Option represents an option for test reporter.
type Option func(*testContext)

// WithMaxParallel returns an option to set the number of parallel.
func WithMaxParallel(i int) Option {
	return func(ctx *testContext) {
		ctx.maxParallel = i
	}
}

// WithWriter returns an option to set the writer.
func WithWriter(w io.Writer) Option {
	return func(ctx *testContext) {
		ctx.w = &mutexWriter{w: w}
	}
}

// WithVerboseLog returns an option to enable verbose log.
func WithVerboseLog() Option {
	return func(ctx *testContext) {
		ctx.verbose = true
	}
}

// WithColorConfig returns an option to set color configuration.
func WithColorConfig(colorConfig *color.Config) Option {
	return func(ctx *testContext) {
		ctx.colorConfig = colorConfig
	}
}

// WithTestSummary returns an option to enable test summary.
func WithTestSummary() Option {
	return func(ctx *testContext) {
		ctx.enabledTestSummary = true
		ctx.testSummary = newTestSummary()
	}
}

// WithoutStdoutCapture disables stdout capture to allow concurrent Run calls.
// Note: Direct writes to os.Stdout will not be detected when this option is used.
func WithoutStdoutCapture() Option {
	return func(ctx *testContext) {
		ctx.skipStdoutCapture = true
	}
}

// testContext holds all fields that are common to all tests.
type testContext struct {
	m sync.Mutex

	w io.Writer

	// Channel used to signal tests that are ready to be run in parallel.
	startParallel chan bool

	// running is the number of tests currently running in parallel.
	// This does not include tests that are waiting for subtests to complete.
	running int

	// numWaiting is the number tests waiting to be run in parallel.
	numWaiting int64

	// maxParallel is a copy of the parallel flag.
	maxParallel int

	// verbose indicates that prints verbose log or not.
	verbose bool

	colorConfig *color.Config

	enabledTestSummary bool
	testSummary        *testSummary

	// skipStdoutCapture disables stdout capture to allow concurrent Run calls.
	skipStdoutCapture bool

	// for FromT
	matcher *matcher

	// tracerProvider creates the node spans. ownsTracerProvider is set when the
	// default provider was created here and must be shut down with the run.
	tracerProvider     trace.TracerProvider
	ownsTracerProvider bool

	// onSlotEvent, if set, is called by waitParallel and release for every change that they
	// make to running or numWaiting. They call it with m held: the calls come in the order of
	// the changes, and the function must not lock m.
	// Only tests set it: they check that order against the TLA+ model in tla/.
	onSlotEvent func(slotEvent)
}

// slotEvent is a change of the parallel-slot counters of a testContext.
// The values are the names of the events in tla/SlotsTrace.tla.
type slotEvent string

const (
	// waitParallel took a count.
	slotAcquired slotEvent = "acquire"
	// waitParallel found the limit reached and waits for a count.
	slotQueued slotEvent = "queue"
	// release gave a count back.
	slotReleased slotEvent = "release"
	// release gave its count to a waiting test.
	slotHandedOver slotEvent = "handover"
)

func (c *testContext) slotChanged(e slotEvent) {
	if c.onSlotEvent != nil {
		c.onSlotEvent(e)
	}
}

func newTestContext(opts ...Option) *testContext {
	ctx := &testContext{
		w:             &nopWriter{},
		startParallel: make(chan bool),
		maxParallel:   1,
		running:       1,           // Set the count to 1 for the main (sequential) test.
		colorConfig:   color.New(), // Always provide a default ColorConfig
	}
	for _, opt := range opts {
		opt(ctx)
	}
	ctx.ensureTracerProvider()
	return ctx
}

func (c *testContext) waitParallel() {
	c.m.Lock()
	if c.running < c.maxParallel {
		c.running++
		c.slotChanged(slotAcquired)
		c.m.Unlock()
		return
	}
	atomic.AddInt64(&c.numWaiting, 1)
	c.slotChanged(slotQueued)
	c.m.Unlock()
	<-c.startParallel
}

func (c *testContext) waitings() int64 {
	return atomic.LoadInt64(&c.numWaiting)
}

func (c *testContext) release() {
	c.m.Lock()
	if c.waitings() == 0 {
		c.running--
		c.slotChanged(slotReleased)
		c.m.Unlock()
		return
	}
	atomic.AddInt64(&c.numWaiting, -1)
	c.slotChanged(slotHandedOver)
	c.m.Unlock()
	c.startParallel <- true // Pick a waiting test to be run.
}

func (c *testContext) print(a ...any) (int, error) {
	if c.w == nil {
		return 0, nil
	}
	return fmt.Fprint(c.w, a...)
}

func (c *testContext) printf(format string, a ...any) (int, error) {
	if c.w == nil {
		return 0, nil
	}
	return fmt.Fprintf(c.w, format, a...)
}

type nopWriter struct{}

func (w *nopWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

type mutexWriter struct {
	m sync.Mutex
	w io.Writer
}

func (w *mutexWriter) Write(p []byte) (int, error) {
	w.m.Lock()
	n, err := w.w.Write(p)
	w.m.Unlock()
	return n, err
}
