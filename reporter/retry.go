package reporter

import (
	"context"

	"github.com/cenkalti/backoff/v4"
)

// RunWithRetry runs f as a subtest of r called name with retry.
func RunWithRetry(ctx context.Context, r Reporter, name string, f func(Reporter), policy RetryPolicy) bool {
	return r.runWithRetry(name, f, policy, runOptions{newTrace: newTraceRequested(ctx)})
}

// RetryPolicy is an interface for the retry backoff policies.
// Build can be called more than once for one node. The backoff.BackOff, the context
// and the cancel function of one call must not share state with those of another call.
type RetryPolicy interface {
	Build(context.Context) (context.Context, func(), backoff.BackOff, error)
}
