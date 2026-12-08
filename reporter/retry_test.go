package reporter

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestRunWithRetry(t *testing.T) {
	var ok bool
	var i int
	r := FromT(t)
	r.Run("wrapper for waiting", func(r Reporter) {
		policy := &constantRetryPolicy{
			interval:   100 * time.Millisecond,
			maxRetries: 1,
		}
		ok = RunWithRetry(context.Background(), r, "run with retry", func(r Reporter) {
			r.Parallel()
			i++
			if i < 2 {
				r.Fatal("fail")
			}
			r.Log("pass")
		}, policy)
	})
	if got, expect := i, 2; got != expect {
		r.Fatalf("expect %d but got %d", expect, got)
	}
	if got, expect := ok, true; got != expect {
		r.Fatalf("expect %t but got %t", expect, got)
	}
}

func TestRunWithRetry_Parallel(t *testing.T) {
	ctx := context.Background()
	retryPolicy := &constantRetryPolicy{
		interval:   time.Microsecond,
		maxRetries: 2,
	}
	t.Run("retry/nil/nil", func(t *testing.T) {
		r := FromT(t)
		var i int
		RunWithRetry(ctx, r, "a", func(r Reporter) {
			RunWithRetry(ctx, r, "b", func(r Reporter) {
				RunWithRetry(ctx, r, "c", func(r Reporter) {
					r.Parallel()
					i++
					if i < 3 {
						r.Error("error")
					}
				}, nil)
			}, nil)
		}, retryPolicy)
	})
	t.Run("nil/retry/nil", func(t *testing.T) {
		r := FromT(t)
		var i int
		RunWithRetry(ctx, r, "a", func(r Reporter) {
			RunWithRetry(ctx, r, "b", func(r Reporter) {
				RunWithRetry(ctx, r, "c", func(r Reporter) {
					r.Parallel()
					i++
					if i < 3 {
						r.Error("error")
					}
				}, nil)
			}, retryPolicy)
		}, nil)
	})
	t.Run("nil/nil/retry", func(t *testing.T) {
		r := FromT(t)
		var i int
		RunWithRetry(ctx, r, "a", func(r Reporter) {
			RunWithRetry(ctx, r, "b", func(r Reporter) {
				RunWithRetry(ctx, r, "c", func(r Reporter) {
					r.Parallel()
					i++
					if i < 3 {
						r.Error("error")
					}
				}, retryPolicy)
			}, nil)
		}, nil)
	})
	t.Run("retry/retry/retry", func(t *testing.T) {
		r := FromT(t)
		var i int
		RunWithRetry(ctx, r, "a", func(r Reporter) {
			RunWithRetry(ctx, r, "b", func(r Reporter) {
				RunWithRetry(ctx, r, "c", func(r Reporter) {
					r.Parallel()
					i++
					if i < 27 {
						r.Error("error")
					}
				}, retryPolicy)
			}, retryPolicy)
		}, retryPolicy)
	})
}

func TestRunWithRetry_ParallelCount(t *testing.T) {
	// Check the running count after the run, not the number of tests running at once.
	// A count that is released twice for one acquisition is exposed by the final value
	// whatever the timing, while the peak depends on how the goroutines are scheduled.
	tests := map[string]struct {
		failures int
	}{
		"succeed on the first attempt": {
			failures: 0,
		},
		"succeed after a retry": {
			failures: 1,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := newTestContext(WithMaxParallel(2), WithWriter(io.Discard))
			r := runWithTestContext(func(r Reporter) {
				for i := range 8 {
					r.Run(fmt.Sprintf("file%d", i), func(r Reporter) {
						r.Parallel()
						var attempts int
						RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
							r.Parallel()
							attempts++
							if attempts <= test.failures {
								r.Fatal("fail")
							}
						}, &constantRetryPolicy{interval: time.Microsecond, maxRetries: 1})
					})
				}
			}, ctx)
			if r.Failed() {
				t.Fatal("run failed")
			}
			if expect, got := 1, ctx.running; got != expect {
				t.Errorf("expect the running count to return to %d but got %d", expect, got)
			}
		})
	}
}

func TestRunWithRetry_MaxElapsedTimeExcludesParallelWait(t *testing.T) {
	// The deadline of the policy passes while the scenario waits in Parallel.
	// That wait does not count, so the scenario is still retried.
	scenario := func(attempts *int) func(Reporter) {
		return func(r Reporter) {
			r.Parallel()
			*attempts++
			if *attempts < 2 {
				r.Fatal("fail")
			}
		}
	}
	// Each function runs in the parent after the scenario has started to wait for it.
	tests := map[string]func(*testContext, *manualRetryPolicy){
		"wait for the parent": func(_ *testContext, policy *manualRetryPolicy) {
			policy.expire()
		},
		"wait for a slot": func(ctx *testContext, policy *manualRetryPolicy) {
			go func() {
				// Gets the only slot when the parent returns, before the scenario asks for it.
				ctx.waitParallel()
				waitQueued(ctx)
				policy.expire()
				ctx.release()
			}()
			waitQueued(ctx)
		},
	}
	for name, wait := range tests {
		t.Run(name, func(t *testing.T) {
			var attempts int
			policy := &manualRetryPolicy{maxRetries: 1}
			ctx := newTestContext(WithWriter(io.Discard))
			r := runWithTestContext(func(r Reporter) {
				RunWithRetry(context.Background(), r, "scenario", scenario(&attempts), policy)
				wait(ctx, policy)
			}, ctx)
			if got, expect := attempts, 2; got != expect {
				t.Errorf("expect %d attempts but got %d", expect, got)
			}
			if r.Failed() {
				t.Error("run failed")
			}
		})
	}
}

func TestRunWithRetry_MaxElapsedTimeStopsRetries(t *testing.T) {
	for name, parallel := range map[string]bool{
		"parallel":   true,
		"sequential": false,
	} {
		t.Run(name, func(t *testing.T) {
			var attempts int
			policy := &manualRetryPolicy{maxRetries: 100}
			ctx := newTestContext(WithWriter(io.Discard))
			r := runWithTestContext(func(r Reporter) {
				RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
					if parallel {
						r.Parallel()
					}
					attempts++
					if attempts == 3 {
						policy.expire()
					}
					r.Fatal("fail")
				}, policy)
			}, ctx)
			if got, expect := attempts, 3; got != expect {
				t.Errorf("expect %d attempts but got %d", expect, got)
			}
			if !r.Failed() {
				t.Error("run did not fail")
			}
		})
	}
}

func TestRunWithRetry_MaxElapsedTimeEndsInterval(t *testing.T) {
	const (
		deadline = 50 * time.Millisecond
		interval = time.Minute
	)
	tests := map[string]struct {
		parallel bool
		policy   *manualRetryPolicy
	}{
		"sequential": {
			policy: &manualRetryPolicy{interval: interval, maxRetries: 1},
		},
		"parallel": {
			parallel: true,
			policy:   &manualRetryPolicy{interval: interval, maxRetries: 1},
		},
		"the deadline is only inside the BackOff": {
			policy: &manualRetryPolicy{
				interval:   interval,
				maxRetries: 1,
				returnContext: func(context.Context) context.Context {
					return context.Background()
				},
			},
		},
		"the deadline is only in the context that Build returns": {
			policy: &manualRetryPolicy{interval: interval, maxRetries: 1, noBackOffContext: true},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var attempts int
			policy := test.policy
			ctx := newTestContext(WithWriter(io.Discard))
			start := time.Now()
			r := runWithTestContext(func(r Reporter) {
				RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
					if test.parallel {
						r.Parallel()
					}
					attempts++
					// The deadline passes while the node waits for the second attempt.
					time.AfterFunc(deadline, policy.expire)
					r.Fatal("fail")
				}, policy)
			}, ctx)
			elapsed := time.Since(start)
			if elapsed < deadline {
				t.Errorf("the run ended after %s, before the deadline", elapsed)
			}
			if elapsed >= interval/2 {
				t.Errorf("the run did not end at the deadline: it took %s", elapsed)
			}
			if got, expect := attempts, 1; got != expect {
				t.Errorf("expect %d attempts but got %d", expect, got)
			}
			if !r.Failed() {
				t.Error("run did not fail")
			}
		})
	}
}

func TestRunWithRetry_PolicyWithoutContext(t *testing.T) {
	var attempts int
	policy := &manualRetryPolicy{
		maxRetries:       1,
		noBackOffContext: true,
		returnContext: func(context.Context) context.Context {
			return nil
		},
	}
	ctx := newTestContext(WithWriter(io.Discard))
	r := runWithTestContext(func(r Reporter) {
		RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
			attempts++
			if attempts < 2 {
				r.Fatal("fail")
			}
		}, policy)
	}, ctx)
	if got, expect := attempts, 2; got != expect {
		t.Errorf("expect %d attempts but got %d", expect, got)
	}
	if r.Failed() {
		t.Error("run failed")
	}
}

func TestRunWithRetry_ResetsBuiltPolicy(t *testing.T) {
	// A policy can change a BackOff after it has created it, as the exponential policy
	// of the schema package does. An ExponentialBackOff uses a new InitialInterval
	// only after Reset.
	policy := retryPolicyFunc(func(ctx context.Context) (context.Context, func(), backoff.BackOff, error) {
		b := backoff.NewExponentialBackOff()
		b.InitialInterval = time.Millisecond
		b.RandomizationFactor = 0
		return ctx, func() {}, b, nil
	})
	for name, parallel := range map[string]bool{
		"parallel":   true,
		"sequential": false,
	} {
		t.Run(name, func(t *testing.T) {
			var attempts int
			ctx := newTestContext(WithWriter(io.Discard))
			r := runWithTestContext(func(r Reporter) {
				RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
					if parallel {
						r.Parallel()
					}
					attempts++
					if attempts < 2 {
						r.Fatal("fail")
					}
				}, policy)
			}, ctx)
			if diff := cmp.Diff([]string{"retry after 1ms"}, r.children[0].logs.infoLogs()); diff != "" {
				t.Errorf("logs differ (-want +got):\n%s", diff)
			}
			if r.Failed() {
				t.Error("run failed")
			}
		})
	}
}

func TestRunWithRetry_ParallelAfterFailedAttempt(t *testing.T) {
	// The first attempt fails before it calls Parallel. The retry that it used
	// still counts when a later attempt calls Parallel.
	var attempts int
	policy := &manualRetryPolicy{maxRetries: 1}
	ctx := newTestContext(WithWriter(io.Discard))
	r := runWithTestContext(func(r Reporter) {
		RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
			attempts++
			if attempts > 1 {
				r.Parallel()
			}
			r.Fatal("fail")
		}, policy)
	}, ctx)
	if got, expect := attempts, 2; got != expect {
		t.Errorf("expect %d attempts but got %d", expect, got)
	}
	if got, expect := policy.builds(), 1; got != expect {
		t.Errorf("expect %d builds but got %d", expect, got)
	}
	if !r.Failed() {
		t.Error("run did not fail")
	}
}

func TestRunWithRetry_AttemptFailsDuringRestart(t *testing.T) {
	// Parallel is called from a goroutine that outlives the first attempt, and that attempt
	// fails while the policy is built again. The retry that the attempt used still counts.
	var (
		attempts int
		builds   atomic.Int32
		building = make(chan struct{}) // closed when the second Build starts
		release  = make(chan struct{}) // closed to let the second Build return
		returned = make(chan struct{}) // closed when Parallel has returned
	)
	policy := retryPolicyFunc(func(ctx context.Context) (context.Context, func(), backoff.BackOff, error) {
		if builds.Add(1) == 2 {
			close(building)
			<-release
		}
		ctx, cancel := context.WithCancel(ctx)
		b := backoff.WithMaxRetries(backoff.NewConstantBackOff(0), 2)
		return ctx, cancel, backoff.WithContext(b, ctx), nil
	})
	ctx := newTestContext(WithWriter(io.Discard))
	r := runWithTestContext(func(r Reporter) {
		RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
			attempts++
			switch attempts {
			case 1:
				go func() {
					r.Parallel()
					close(returned)
				}()
				select {
				case <-building:
				case <-time.After(10 * time.Second):
					r.Error("the policy was not built again while the first attempt ran")
				}
			case 2:
				close(release)
				<-returned
			}
			r.Fatal("fail")
		}, policy)
	}, ctx)
	if got, expect := attempts, 3; got != expect {
		t.Errorf("expect %d attempts but got %d", expect, got)
	}
	if got, expect := int(builds.Load()), 2; got != expect {
		t.Errorf("expect %d builds but got %d", expect, got)
	}
	if !r.Failed() {
		t.Error("run did not fail")
	}
}

func TestRunWithRetry_BuildFailsAfterParallel(t *testing.T) {
	tests := map[string]struct {
		failures       int
		expectAttempts int
		expectFailed   bool
		expectErrors   []string
	}{
		"the scenario fails": {
			failures:       1,
			expectAttempts: 1,
			expectFailed:   true,
			expectErrors:   []string{"invalid retry policy: build 2 failed", "fail"},
		},
		"the scenario passes": {
			failures:       0,
			expectAttempts: 1,
			expectFailed:   false,
			expectErrors:   nil,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var attempts int
			policy := &manualRetryPolicy{maxRetries: 1, failBuildFrom: 2}
			ctx := newTestContext(WithWriter(io.Discard))
			r := runWithTestContext(func(r Reporter) {
				RunWithRetry(context.Background(), r, "scenario", func(r Reporter) {
					r.Parallel()
					attempts++
					if attempts <= test.failures {
						r.Fatal("fail")
					}
				}, policy)
			}, ctx)
			if got, expect := attempts, test.expectAttempts; got != expect {
				t.Errorf("expect %d attempts but got %d", expect, got)
			}
			if got, expect := r.Failed(), test.expectFailed; got != expect {
				t.Errorf("expect failed %t but got %t", expect, got)
			}
			if diff := cmp.Diff(test.expectErrors, r.children[0].logs.errorLogs(), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("error logs differ (-want +got):\n%s", diff)
			}
		})
	}
}

// waitQueued returns when a test waits for a parallel slot.
func waitQueued(ctx *testContext) {
	for ctx.waitings() == 0 {
		time.Sleep(time.Millisecond)
	}
}

// manualRetryPolicy is a constant policy without a clock: the test ends its deadline
// with expire, so that a test of maxElapsedTime does not depend on timing.
type manualRetryPolicy struct {
	interval      time.Duration
	maxRetries    uint64
	failBuildFrom int // the first Build call that fails, counted from 1; 0 for none
	// By default the deadline is inside the BackOff and Build returns the same context,
	// as the policies of the schema package do. Each of these changes one of the two.
	noBackOffContext bool
	returnContext    func(context.Context) context.Context

	m       sync.Mutex
	cancels []func()
}

func (p *manualRetryPolicy) Build(ctx context.Context) (context.Context, func(), backoff.BackOff, error) {
	p.m.Lock()
	defer p.m.Unlock()
	if n := len(p.cancels) + 1; p.failBuildFrom > 0 && n >= p.failBuildFrom {
		p.cancels = append(p.cancels, func() {})
		return nil, nil, nil, fmt.Errorf("build %d failed", n)
	}
	ctx, cancel := context.WithCancel(ctx)
	p.cancels = append(p.cancels, cancel)
	b := backoff.WithMaxRetries(backoff.NewConstantBackOff(p.interval), p.maxRetries)
	if !p.noBackOffContext {
		b = backoff.WithContext(b, ctx)
	}
	if p.returnContext != nil {
		ctx = p.returnContext(ctx)
	}
	return ctx, cancel, b, nil
}

// builds returns the number of Build calls.
func (p *manualRetryPolicy) builds() int {
	p.m.Lock()
	defer p.m.Unlock()
	return len(p.cancels)
}

// expire ends the deadline of the policy that the last Build call returned.
func (p *manualRetryPolicy) expire() {
	p.m.Lock()
	defer p.m.Unlock()
	p.cancels[len(p.cancels)-1]()
}

type retryPolicyFunc func(context.Context) (context.Context, func(), backoff.BackOff, error)

func (f retryPolicyFunc) Build(ctx context.Context) (context.Context, func(), backoff.BackOff, error) {
	return f(ctx)
}

type constantRetryPolicy struct {
	interval       time.Duration
	maxRetries     uint64
	maxElapsedTime time.Duration
}

func (p *constantRetryPolicy) Build(ctx context.Context) (context.Context, func(), backoff.BackOff, error) {
	b := backoff.WithMaxRetries(backoff.NewConstantBackOff(p.interval), p.maxRetries)
	cancel := func() {}
	if p.maxElapsedTime > 0 {
		ctx, cancel = context.WithTimeout(ctx, p.maxElapsedTime)
		b = backoff.WithContext(b, ctx)
	}
	return ctx, cancel, b, nil
}
