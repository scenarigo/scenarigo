package reporter

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// parallelAt is where the function of a node calls Parallel. It calls Parallel once at most:
// TestParallel_CalledTwice covers a second call.
type parallelAt int

const (
	parallelNever parallelAt = iota
	parallelFirst
	parallelAfterSection
)

type endKind int

const (
	endReturn endKind = iota
	endFail
	endFailNow
	endSkipNow
	endPanic
)

func (e endKind) String() string {
	return [...]string{"return", "Fail", "FailNow", "SkipNow", "panic"}[e]
}

type treeNode struct {
	name     string
	parallel parallelAt
	retry    bool
	// failAttempts is the number of first attempts that call FailNow instead of ending with end.
	failAttempts int
	end          endKind
	children     []*treeNode
	teardowns    []*treeNode
	cleanups     []endKind
}

func (n *treeNode) String() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *treeNode) write(b *strings.Builder) {
	b.WriteString(n.name)
	var attrs []string
	switch n.parallel {
	case parallelFirst:
		attrs = append(attrs, "Parallel")
	case parallelAfterSection:
		attrs = append(attrs, "section+Parallel")
	}
	if n.retry {
		attrs = append(attrs, fmt.Sprintf("retry fail=%d", n.failAttempts))
	}
	if n.end != endReturn {
		attrs = append(attrs, "end="+n.end.String())
	}
	if len(attrs) > 0 {
		fmt.Fprintf(b, "[%s]", strings.Join(attrs, " "))
	}
	writeList := func(open, closing string, nodes []*treeNode) {
		if len(nodes) == 0 {
			return
		}
		b.WriteString(open)
		for i, c := range nodes {
			if i > 0 {
				b.WriteString(" ")
			}
			c.write(b)
		}
		b.WriteString(closing)
	}
	writeList("(", ")", n.children)
	writeList(" td{", "}", n.teardowns)
	if len(n.cleanups) > 0 {
		ends := make([]string, len(n.cleanups))
		for i, e := range n.cleanups {
			ends[i] = e.String()
		}
		fmt.Fprintf(b, " cu{%s}", strings.Join(ends, " "))
	}
}

const (
	treeMaxDepth   = 3
	treeMaxRetries = 2
)

type treeGenerator struct {
	rng   *rand.Rand
	nodes int
}

// node generates a node at depth. A node that the test does not start with Run or RunWithRetry
// (the root and a teardown) never calls Parallel: the reporter does not support it there.
func (g *treeGenerator) node(depth int, runAsChild bool) *treeNode {
	g.nodes++
	n := &treeNode{name: fmt.Sprintf("t%d", g.nodes)}
	if runAsChild {
		n.name = fmt.Sprintf("n%d", g.nodes)
		n.parallel = parallelAt(g.rng.IntN(3))
		if g.rng.IntN(4) == 0 {
			n.retry = true
			n.failAttempts = g.rng.IntN(treeMaxRetries + 2)
		}
	}
	if g.rng.IntN(2) == 0 {
		n.end = endKind(1 + g.rng.IntN(4))
	}
	if depth < treeMaxDepth {
		for range g.rng.IntN(4) {
			n.children = append(n.children, g.node(depth+1, true))
		}
		for range g.rng.IntN(3) {
			n.teardowns = append(n.teardowns, g.node(depth+1, false))
		}
	}
	// A cleanup neither calls Parallel nor ends its goroutine (FailNow, SkipNow): the reporter
	// supports neither.
	for range g.rng.IntN(3) {
		n.cleanups = append(n.cleanups, []endKind{endReturn, endFail, endPanic}[g.rng.IntN(3)])
	}
	return n
}

// invariantProbe checks the parallel limit in every section of a run.
// Lock order: mu, then the context's mutex.
type invariantProbe struct {
	ctx *testContext

	mu         sync.Mutex
	inSection  int
	violations []string
	registered []registered

	// events are the steps of the run that the context's mutex orders, in that order.
	// The context's mutex guards them.
	events []probeEvent
}

// registered is test code that the reporter has to run exactly once.
type registered struct {
	label string
	runs  int
}

// probeEvent is a change of the counters of the test context, or the start of a section.
type probeEvent struct {
	slot slotEvent // empty for a section
	node *treeNode // the node of the section
	part string    // which section of the node
}

// The sections of a node.
const (
	sectionBefore  = "before children"
	sectionAfter   = "after children"
	sectionCleanup = "cleanup"
)

// section checks that every section in progress holds a count of the limit. A count is
// acquired before a section starts and given back after it ends, so the check has no false
// positive. A section contains no child run, so a parent blocked in Run is never in one.
func (p *invariantProbe) section(n *treeNode, part string) {
	p.mu.Lock()
	p.inSection++
	p.ctx.m.Lock()
	running, limit := p.ctx.running, p.ctx.maxParallel
	p.events = append(p.events, probeEvent{node: n, part: part})
	p.ctx.m.Unlock()
	if p.inSection > running || running > limit {
		p.violations = append(p.violations, fmt.Sprintf(
			"%s %s: expect sections in progress <= running count <= limit but got %d, %d, %d",
			n.name, part, p.inSection, running, limit))
	}
	p.mu.Unlock()

	runtime.Gosched()

	p.mu.Lock()
	p.inSection--
	p.mu.Unlock()
}

// expectRun registers code that the reporter has to run once and returns the function that
// records its run.
func (p *invariantProbe) expectRun(label string) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := len(p.registered)
	p.registered = append(p.registered, registered{label: label})
	return func() {
		p.mu.Lock()
		p.registered[id].runs++
		p.mu.Unlock()
	}
}

func (p *invariantProbe) run(r Reporter, n *treeNode) {
	if !n.retry {
		called := p.expectRun("function of " + n.name)
		r.Run(n.name, func(r Reporter) {
			called()
			p.body(r, n, 1)
		})
		return
	}
	// A failing attempt has to be followed by another one while the policy allows a retry.
	// The test does not predict whether an attempt after the first failAttempts fails, so it
	// does not check the attempts after that one: neither a retry that is missing there nor
	// an attempt that should not have started is noticed.
	called := make([]func(), min(n.failAttempts, treeMaxRetries)+1)
	for i := range called {
		called[i] = p.expectRun(fmt.Sprintf("function of %s (attempt %d)", n.name, i+1))
	}
	// Attempts run one after another.
	var attempt int
	RunWithRetry(context.Background(), r, n.name, func(r Reporter) {
		attempt++
		if attempt <= len(called) {
			called[attempt-1]()
		}
		p.body(r, n, attempt)
	}, &constantRetryPolicy{interval: time.Microsecond, maxRetries: treeMaxRetries})
}

func (p *invariantProbe) body(r Reporter, n *treeNode, attempt int) {
	// A function that the reporter starts has to get to its last section, also when it
	// waits in Parallel on the way.
	last := p.expectRun("last section of " + n.name)
	if n.parallel == parallelFirst {
		r.Parallel()
	}
	p.section(n, sectionBefore)
	if n.parallel == parallelAfterSection {
		r.Parallel()
	}
	for _, td := range n.teardowns {
		ran := p.expectRun("teardown " + td.name)
		r.Teardown(td.name, func(r Reporter) {
			ran()
			p.body(r, td, 1)
		})
	}
	for i, end := range n.cleanups {
		ran := p.expectRun(fmt.Sprintf("cleanup %d of %s", i, n.name))
		r.Cleanup(func() {
			ran()
			p.section(n, sectionCleanup)
			switch end {
			case endFail:
				r.Fail()
			case endPanic:
				panic("cleanup panics")
			}
		})
	}
	for _, c := range n.children {
		p.run(r, c)
	}
	p.section(n, sectionAfter)
	last()
	if attempt <= n.failAttempts {
		r.FailNow()
	}
	switch n.end {
	case endFail:
		r.Fail()
	case endFailNow:
		r.FailNow()
	case endSkipNow:
		r.SkipNow()
	case endPanic:
		panic("node panics")
	}
}

func TestParallel_RandomTrees(t *testing.T) {
	const seeds = 400
	for _, limit := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			for seed := range uint64(seeds) {
				g := &treeGenerator{rng: rand.New(rand.NewPCG(uint64(limit), seed))} //nolint:gosec // reproducible test input
				root := g.node(0, false)
				root.name = "root"
				if _, ended := runTree(t, fmt.Sprintf("seed=%d", seed), limit, root); !ended {
					t.Fatalf("stopped at seed=%d because its run did not end", seed)
				}
			}
		})
	}
}

// runTree runs root as the subtest name with the parallel limit and checks the run.
// It returns the events of the run, and whether the run ended. If it did not, the caller has
// to stop: the goroutines of a blocked run never end, so they would pile up.
// A subtest that -run or -skip filters out does not start: its events are nil, which the
// events of a run that ended never are, and it counts as ended.
func runTree(t *testing.T, name string, limit int, root *treeNode) ([]probeEvent, bool) {
	t.Helper()
	var started, ended bool
	var events []probeEvent
	t.Run(name, func(t *testing.T) {
		started = true
		defer func() {
			if t.Failed() {
				t.Logf("tree: %s", root)
			}
		}()
		ctx := newTestContext(WithMaxParallel(limit), WithWriter(io.Discard))
		p := &invariantProbe{ctx: ctx}
		ctx.onSlotEvent = func(e slotEvent) { p.events = append(p.events, probeEvent{slot: e}) }
		// Every other expectation is registered by code that the reporter runs,
		// so without this one a reporter that runs nothing passes.
		called := p.expectRun("function of root")
		runWithin(t, func(r Reporter) {
			called()
			p.body(r, root, 1)
		}, ctx)
		ended = true

		p.mu.Lock()
		defer p.mu.Unlock()
		for i, v := range p.violations {
			if i == 3 {
				t.Errorf("and %d more violations", len(p.violations)-i)
				break
			}
			t.Error(v)
		}
		for _, reg := range p.registered {
			if reg.runs != 1 {
				t.Errorf("expect the %s to run once but got %d runs", reg.label, reg.runs)
			}
		}
		if got, expect := runningCount(ctx), 1; got != expect {
			t.Errorf("expect the running count to return to %d but got %d", expect, got)
		}
		if got, expect := ctx.waitings(), int64(0); got != expect {
			t.Errorf("expect %d waiting tests but got %d", expect, got)
		}
		ctx.m.Lock()
		events = append([]probeEvent{}, p.events...)
		ctx.m.Unlock()
	})
	return events, !started || ended
}
