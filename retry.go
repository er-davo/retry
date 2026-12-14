package retry

import (
	"context"
	"time"
)

type noRetrier struct{}

// Do executes the provided AttemptFunc once unless the context is already done.
func (n noRetrier) Do(ctx context.Context, f AttemptFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return f(0)
}

// NoRetry returns a Retrier that executes the operation once without retries
// and returns the attempt error unchanged. It is useful as a no-op retrier in
// mocks and tests.
func NoRetry() Retrier {
	return noRetrier{}
}

// RetryOption configures a Retrier.
type RetryOption func(*retrier)

// AttemptFunc represents a single retryable operation.
// The argument is the zero-based attempt number.
// Returning nil indicates success; a non-nil error triggers retry logic.
type AttemptFunc func(int) error

// IsRetryableFunc determines whether an error is retryable.
// Returning false stops retries immediately.
type IsRetryableFunc func(error) bool

// Retrier executes an operation with retry semantics.
type Retrier interface {
	// Do executes the provided AttemptFunc until it succeeds,
	// the context is canceled, or retry limits are exceeded.
	Do(context.Context, AttemptFunc) error
}

type retrier struct {
	backoff     Backoff
	maxAttempts int
	isRetryable IsRetryableFunc
}

// New creates a new Retrier with optional configuration.
// By default, it uses:
//   - a linear backoff
//   - a maximum of 3 attempts
//   - a retryable check that retries on any non-nil error
func New(opts ...RetryOption) Retrier {
	r := &retrier{
		backoff:     defaultBackoff(),
		maxAttempts: defaultAttempts(),
		isRetryable: defaultIsRetryableFunc(),
	}

	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}

	// Negative values are invalid; treat them as a single attempt.
	if r.maxAttempts < 0 {
		r.maxAttempts = 1
	}
	if r.backoff == nil {
		r.backoff = defaultBackoff()
	}
	if r.isRetryable == nil {
		r.isRetryable = defaultIsRetryableFunc()
	}

	return r
}

// Do runs the provided AttemptFunc according to the retry configuration.
//
// The function:
//   - stops immediately if the context is canceled
//   - retries while attempts remain (or indefinitely if maxAttempts == 0)
//   - applies the configured backoff between attempts
//   - stops early if an error is deemed non-retryable
//   - does not wait for backoff after the final failed attempt
func (r retrier) Do(ctx context.Context, f AttemptFunc) error {
	for attempt := 0; ; attempt++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		err := f(attempt)
		if err == nil {
			return nil
		}

		if IsUnretryable(err) {
			return err
		}
		if r.isRetryable != nil && !r.isRetryable(err) {
			return NewUnretryableError(err)
		}

		if r.maxAttempts > 0 && attempt+1 >= r.maxAttempts {
			return &ExhaustedError{
				Attempts: attempt + 1,
				LastErr:  err,
			}
		}

		timer := time.NewTimer(r.backoff.Next(attempt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// defaultAttempts returns the default maximum number of retry attempts.
func defaultAttempts() int {
	return 3
}

// defaultBackoff returns the default backoff strategy.
func defaultBackoff() Backoff {
	return LinearBackoff{
		Base:   time.Second,
		Step:   time.Second,
		Max:    10 * time.Second,
		Jitter: 0.1,
	}
}

// defaultIsRetryableFunc retries on any non-nil error.
func defaultIsRetryableFunc() IsRetryableFunc {
	return func(err error) bool {
		return err != nil
	}
}

// WithMaxAttempts sets the maximum total number of attempts, including the
// initial one. A value of 0 means unlimited attempts until the context is
// canceled. Negative values are treated as 1 attempt.
func WithMaxAttempts(maxAttempts int) RetryOption {
	return func(r *retrier) {
		r.maxAttempts = maxAttempts
	}
}

// WithBackoff sets a custom backoff strategy. A nil backoff is ignored.
func WithBackoff(backoff Backoff) RetryOption {
	return func(r *retrier) {
		if backoff != nil {
			r.backoff = backoff
		}
	}
}

// WithIsRetryableFunc sets a custom function to determine
// whether an error should be retried. A nil function resets the default
// behavior, which retries on any non-nil error.
func WithIsRetryableFunc(isRetryable IsRetryableFunc) RetryOption {
	return func(r *retrier) {
		if isRetryable == nil {
			r.isRetryable = defaultIsRetryableFunc()
			return
		}
		r.isRetryable = isRetryable
	}
}
