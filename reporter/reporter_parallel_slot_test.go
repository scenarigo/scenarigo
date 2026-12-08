package reporter

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The bounds fail a test that would otherwise block the test binary. A wait inside a run
// gives up before the run's own bound, so that its message is reported and the run can
// still end before the test does.
const (
	runTimeout      = 10 * time.Second
	slotTestTimeout = 5 * time.Second
)

// runWithin runs f like runWithTestContext but fails the test if the run does not end
// within runTimeout.
func runWithin(t *testing.T, f func(Reporter), ctx *testContext) *reporter {
	t.Helper()
	ch := make(chan *reporter, 1)
	go func() {
		ch <- runWithTestContext(f, ctx)
	}()
	select {
	case r := <-ch:
		return r
	case <-time.After(runTimeout):
		t.Fatalf("the run did not end within %s", runTimeout)
		return nil
	}
}

func runningCount(ctx *testContext) int {
	ctx.m.Lock()
	defer ctx.m.Unlock()
	return ctx.running
}

// slotProbe measures how many sections of test code run at once.
// A section stays open until another section starts (the limit is exceeded) or until
// every other unfinished tree is queued for a slot, which is the state a run settles in
// while the section holds the only slot. So an overlap is observed whatever the
// scheduling, and a correct run never waits for a timer.
type slotProbe struct {
	t   *testing.T
	ctx *testContext

	mu         sync.Mutex
	running    int
	peak       int
	unfinished int
}

func (p *slotProbe) section() {
	p.mu.Lock()
	p.running++
	p.peak = max(p.peak, p.running)
	p.mu.Unlock()

	deadline := time.Now().Add(slotTestTimeout)
	for {
		p.mu.Lock()
		overlapped := p.running > 1
		others := int64(p.unfinished - 1)
		p.mu.Unlock()
		if overlapped || p.ctx.waitings() == others {
			break
		}
		if time.Now().After(deadline) {
			p.t.Errorf("the other %d trees did not queue for a slot within %s", others, slotTestTimeout)
			break
		}
		time.Sleep(time.Millisecond)
	}

	p.mu.Lock()
	p.running--
	p.mu.Unlock()
}

// finish marks the end of the last section of a tree.
func (p *slotProbe) finish() {
	p.mu.Lock()
	p.unfinished--
	p.mu.Unlock()
}

func TestParallel_TeardownAndCleanupRunInsideTheSlot(t *testing.T) {
	const trees = 3
	// Each shape is one tree. Only one node of a tree looks for a slot at a time, and a
	// tree calls finish in its last section.
	tests := map[string]func(r Reporter, p *slotProbe){
		"parallel node": func(r Reporter, p *slotProbe) {
			r.Parallel()
			r.Teardown("teardown", func(Reporter) { p.section() })
			r.Cleanup(func() { p.section(); p.finish() })
			p.section()
		},
		"parallel node in a parallel node": func(r Reporter, p *slotProbe) {
			r.Parallel()
			r.Run("scenario", func(r Reporter) {
				r.Parallel()
				r.Teardown("teardown", func(Reporter) { p.section() })
				r.Cleanup(func() { p.section(); p.finish() })
				p.section()
			})
		},
		"attempt of a node with a retry policy": func(r Reporter, p *slotProbe) {
			r.Parallel()
			RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
				r.Parallel()
				r.Teardown("teardown", func(Reporter) { p.section() })
				r.Cleanup(func() { p.section(); p.finish() })
				p.section()
			}, &constantRetryPolicy{interval: time.Microsecond, maxRetries: 1})
		},
		// Either a teardown or a cleanup alone must make the node take a count back.
		"parallel node with parallel children and a teardown": func(r Reporter, p *slotProbe) {
			r.Parallel()
			r.Teardown("teardown", func(Reporter) { p.section(); p.finish() })
			p.section()
			r.Run("child", func(r Reporter) {
				r.Parallel()
				p.section()
			})
		},
		"parallel node with parallel children and a cleanup": func(r Reporter, p *slotProbe) {
			r.Parallel()
			r.Cleanup(func() { p.section(); p.finish() })
			p.section()
			r.Run("child", func(r Reporter) {
				r.Parallel()
				p.section()
			})
		},
	}
	for name, tree := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := newTestContext(WithMaxParallel(1), WithWriter(io.Discard))
			p := &slotProbe{t: t, ctx: ctx, unfinished: trees}
			r := runWithin(t, func(r Reporter) {
				for i := range trees {
					r.Run(fmt.Sprintf("tree%d", i), func(r Reporter) {
						tree(r, p)
					})
				}
			}, ctx)
			if r.Failed() {
				t.Fatal("run failed")
			}
			if got, expect := p.peak, 1; got != expect {
				t.Errorf("expect %d sections at most to run at once but got %d", expect, got)
			}
		})
	}
}

func TestParallel_CountIsBalanced(t *testing.T) {
	retryPolicy := &constantRetryPolicy{interval: time.Microsecond, maxRetries: 1}
	parallelChild := func(r Reporter) {
		r.Run("child", func(r Reporter) { r.Parallel() })
	}
	tests := map[string]func(r Reporter){
		"sequential node": func(r Reporter) {
			r.Run("node", func(Reporter) {})
		},
		"sequential node with a parallel child": func(r Reporter) {
			r.Run("node", parallelChild)
		},
		"parallel node": func(r Reporter) {
			r.Run("node", func(r Reporter) { r.Parallel() })
		},
		"parallel node with a teardown": func(r Reporter) {
			r.Run("node", func(r Reporter) {
				r.Parallel()
				r.Teardown("teardown", func(Reporter) {})
			})
		},
		"parallel node with a parallel child": func(r Reporter) {
			r.Run("node", func(r Reporter) {
				r.Parallel()
				parallelChild(r)
			})
		},
		"parallel node with a parallel child and a teardown": func(r Reporter) {
			r.Run("node", func(r Reporter) {
				r.Parallel()
				r.Teardown("teardown", func(Reporter) {})
				parallelChild(r)
			})
		},
		"parallel node with a parallel child and a cleanup": func(r Reporter) {
			r.Run("node", func(r Reporter) {
				r.Parallel()
				r.Cleanup(func() {})
				parallelChild(r)
			})
		},
		"parallel attempt": func(r Reporter) {
			RunWithRetry(context.Background(), r, "node", func(r Reporter) {
				r.Parallel()
			}, retryPolicy)
		},
		"parallel attempt with a parallel child": func(r Reporter) {
			RunWithRetry(context.Background(), r, "node", func(r Reporter) {
				r.Parallel()
				parallelChild(r)
			}, retryPolicy)
		},
		"parallel attempt with a parallel child in a parallel node": func(r Reporter) {
			r.Run("file", func(r Reporter) {
				r.Parallel()
				RunWithRetry(context.Background(), r, "node", func(r Reporter) {
					r.Parallel()
					parallelChild(r)
				}, retryPolicy)
			})
		},
		"retried parallel attempt with a parallel child": func(r Reporter) {
			var attempts atomic.Int32
			RunWithRetry(context.Background(), r, "node", func(r Reporter) {
				r.Parallel()
				parallelChild(r)
				if attempts.Add(1) == 1 {
					r.Fatal("fail")
				}
			}, retryPolicy)
		},
		"sequential attempt with a parallel child": func(r Reporter) {
			RunWithRetry(context.Background(), r, "node", parallelChild, retryPolicy)
		},
	}
	for name, f := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := newTestContext(WithMaxParallel(2), WithWriter(io.Discard))
			r := runWithin(t, f, ctx)
			if r.Failed() {
				t.Fatal("run failed")
			}
			if got, expect := runningCount(ctx), 1; got != expect {
				t.Errorf("expect the running count to return to %d but got %d", expect, got)
			}
			if got, expect := ctx.waitings(), int64(0); got != expect {
				t.Errorf("expect %d waiting tests but got %d", expect, got)
			}
		})
	}
}

// signalWriter closes found once the written output contains substr.
type signalWriter struct {
	mu     sync.Mutex
	out    strings.Builder
	substr string
	found  chan struct{}
}

func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.out.Write(p)
	select {
	case <-w.found:
	default:
		if strings.Contains(w.out.String(), w.substr) {
			close(w.found)
		}
	}
	return len(p), nil
}

func TestParallel_NoSlotWaitAfterParallelChildren(t *testing.T) {
	// The report of a top-level test is printed once its done is received.
	w := &signalWriter{substr: "\tnode\t", found: make(chan struct{})}
	ctx := newTestContext(WithMaxParallel(1), WithWriter(w))
	r := runWithin(t, func(r Reporter) {
		r.Run("node", func(r Reporter) {
			r.Parallel()
			r.Run("child", func(r Reporter) {
				r.Parallel()
				// Queue another holder of the limit, which takes the only slot when the child
				// ends and keeps it until the parent is done. The parent has nothing left to
				// run, so it must end without waiting for a slot.
				go func() {
					ctx.waitParallel()
					defer ctx.release()
					select {
					case <-w.found:
					case <-time.After(slotTestTimeout):
						t.Errorf("the parent did not end within %s while another test held the only slot", slotTestTimeout)
					}
				}()
				deadline := time.Now().Add(slotTestTimeout)
				for ctx.waitings() != 1 {
					if time.Now().After(deadline) {
						t.Errorf("the other holder did not queue within %s", slotTestTimeout)
						return
					}
					time.Sleep(time.Millisecond)
				}
			})
		})
	}, ctx)
	if r.Failed() {
		t.Fatal("run failed")
	}
	if got, expect := runningCount(ctx), 1; got != expect {
		t.Errorf("expect the running count to return to %d but got %d", expect, got)
	}
}

func TestParallel_CalledTwice(t *testing.T) {
	const msg = "Parallel called multiple times"
	tests := map[string]func(r Reporter, f func(Reporter)){
		"node without a retry policy": func(r Reporter, f func(Reporter)) {
			r.Run("node", f)
		},
		"attempt of a node with a retry policy": func(r Reporter, f func(Reporter)) {
			RunWithRetry(context.Background(), r, "node", f, &constantRetryPolicy{interval: time.Microsecond})
		},
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			var tornDown atomic.Bool
			ctx := newTestContext(WithMaxParallel(2), WithWriter(io.Discard))
			r := runWithin(t, func(r Reporter) {
				run(r, func(r Reporter) {
					r.Teardown("teardown", func(Reporter) { tornDown.Store(true) })
					r.Parallel()
					r.Parallel()
				})
			}, ctx)
			if got, expect := len(r.children), 1; got != expect {
				t.Fatalf("expect %d child but got %d", expect, got)
			}
			node := r.children[0]
			if !node.Failed() {
				t.Error("expect the node to fail")
			}
			if errs := node.logs.errorLogs(); !strings.Contains(strings.Join(errs, "\n"), msg) {
				t.Errorf("expect an error log containing %q but got %q", msg, errs)
			}
			if !tornDown.Load() {
				t.Error("expect the teardown to run")
			}
			if got, expect := runningCount(ctx), 1; got != expect {
				t.Errorf("expect the running count to return to %d but got %d", expect, got)
			}
		})
	}
}
