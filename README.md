# retry

[![Tests](https://github.com/er-davo/retry/actions/workflows/go.yaml/badge.svg)](https://github.com/er-davo/retry/actions/workflows/go.yaml)

A small Go package for executing operations with retries.

The package provides:

* Pluggable backoff strategies (fixed, linear, exponential) with jitter
* Context-aware cancellation and timeouts
* Retry limits (including infinite retries)
* Explicit handling of non-retryable errors
* Typed exhausted-retry errors
* Zero runtime dependencies

---

## Installation

```bash
go get github.com/er-davo/retry
```

---

## Quick start

```go
err := retry.Do(ctx, 3, func(attempt int) error {
    return callExternalService()
})
```

* `3` is the **total number of attempts**, including the initial call
  (1 initial attempt + 2 retries)
* `attempt` is zero-based
* returning `nil` stops retries immediately
* returning an error triggers retry logic
* backoff is applied **between** attempts only; there is no wait after the
  final failed attempt

The default configuration uses up to 3 attempts and a linear backoff with a
1s base, 1s step, 10s cap and 10% jitter.

---

## Retrier

For more control, use the configurable `Retrier`:

```go
r := retry.New(
    retry.WithMaxAttempts(5),
    retry.WithBackoff(retry.ExponentialBackoff{
        Base:   time.Second,
        Factor: 2,
        Max:    30 * time.Second,
        Jitter: 0.2,
    }),
)

err := r.Do(ctx, func(attempt int) error {
    return doWork()
})
```

A `Retrier` is safe for concurrent use as long as its `Backoff` is safe for
concurrent use. The built-in backoff strategies are stateless and safe to
share.

---

## Backoff strategies

### Fixed backoff

```go
retry.FixedBackoff{
    Interval: time.Second,
    Jitter:   0.1,
}
```

### Linear backoff

```go
retry.LinearBackoff{
    Base:   time.Second,
    Step:   time.Second,
    Max:    10 * time.Second,
    Jitter: 0.1,
}
```

### Exponential backoff

```go
retry.ExponentialBackoff{
    Base:   time.Second,
    Factor: 2,
    Max:    30 * time.Second,
    Jitter: 0.2,
}
```

All backoff strategies support optional jitter to reduce coordinated retries
(thundering herd problem). Jitter is a fraction in `(0, 1)` applied as a
multiplicative variation in `[-Jitter, +Jitter]`; jitter is still applied after
a delay reaches `Max`, and the final result is capped at `Max`. Values outside
`(0, 1)` disable jitter.

Invalid configuration values are sanitized to keep delays non-negative and
bounded:

* negative durations and attempts are treated as zero
* non-positive or `NaN` exponential factors fall back to `1`
* exponential and linear growth saturates instead of overflowing

Custom backoff strategies implement:

```go
type Backoff interface {
    Next(attempt int) time.Duration
}
```

`attempt` is zero-based: `0` is the delay after the first failed attempt.

---

## Retry limits

```go
retry.WithMaxAttempts(3)
```

* `maxAttempts > 0` — total number of attempts, including the initial one
* `maxAttempts == 0` — retry indefinitely until the context is canceled
* `maxAttempts < 0` — treated as a single attempt

---

## No retries

`NoRetry` returns a `Retrier` that executes the operation once and returns its
error unchanged. It is useful as a mock or in tests where retries are not
needed:

```go
var r retry.Retrier = retry.New(
    retry.WithMaxAttempts(5),
    retry.WithBackoff(retry.ExponentialBackoff{Base: time.Second, Factor: 2}),
)
if testMode {
    r = retry.NoRetry()
}

err := r.Do(ctx, func(attempt int) error {
    return doWork()
})
```

If the context is already canceled, `NoRetry` returns the context error without
calling the operation.

---

## Non-retryable errors

There are two ways to stop retries immediately.

### 1. `IsRetryableFunc`

The retrier can decide whether an error is retryable:

```go
r := retry.New(
    retry.WithIsRetryableFunc(func(err error) bool {
        // return false for errors that should NOT be retried
        return !errors.Is(err, ErrPermanent)
    }),
)
```

If an attempt returns an error and `IsRetryableFunc` returns `false`, the retry
loop stops immediately. The retrier wraps the original error into an
`UnretryableError`:

```go
if retry.IsUnretryable(err) {
    // retry stopped because the error was marked as non-retryable
}

var ure *retry.UnretryableError
if errors.As(err, &ure) {
    // same check using errors.As
}
```

The original error is preserved and can be inspected using `errors.Is`,
`errors.As`, or `errors.Unwrap`. Passing a `nil` function resets the default
behavior (retry on any non-nil error).

### 2. Returning `NewUnretryableError` from an attempt

An attempt can mark an error as permanent itself:

```go
err := r.Do(ctx, func(attempt int) error {
    if errors.Is(err, ErrPermanent) {
        return retry.NewUnretryableError(err)
    }
    return err
})
```

This can also be wrapped, for example with `fmt.Errorf("save: %w",
retry.NewUnretryableError(err))`. The retrier detects the marker, stops
retrying, and returns the error unchanged.

`NewUnretryableError(nil)` returns `nil`; an error that is already marked is
returned unchanged.

---

## Error handling

Callers can distinguish why `Do` stopped:

* **success** — `Do` returns `nil`
* **attempts exhausted** — `Do` returns `*retry.ExhaustedError` with `Attempts`
  and `LastErr` fields; `errors.Is(err, retry.ErrExhausted)` is true, and the
  last attempt error is available through `errors.Is`, `errors.As`, or
  `errors.Unwrap`
* **context canceled or deadline exceeded** — `Do` returns `ctx.Err()`
* **non-retryable error** — as described above

```go
err := r.Do(ctx, func(attempt int) error {
    return callExternalService()
})

switch {
case err == nil:
    // success
case errors.Is(err, retry.ErrExhausted):
    var exhausted *retry.ExhaustedError
    if errors.As(err, &exhausted) {
        log.Printf("gave up after %d attempts: %v", exhausted.Attempts, exhausted.LastErr)
    }
case retry.IsUnretryable(err):
    // permanent error
case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
    // canceled or timed out
}
```

---

## Context handling

The retry loop respects `context.Context`:

* retries stop immediately when the context is canceled
* backoff waiting is interrupted on cancellation
* an operation is not started if the context is already done

The operation itself should also honor the context (for example, by using an
HTTP client created with `http.NewRequestWithContext`). The package can only
stop scheduling new attempts; it cannot interrupt a blocking function that
ignores cancellation.

This makes the package safe to use in:

* HTTP handlers
* gRPC requests
* background workers

---

## Design notes

* Backoff strategies are fully decoupled from retry logic
* `Retrier` is immutable after construction and safe for concurrent use when the
  configured `Backoff` is safe for concurrent use
* `NoRetry` is intentionally lightweight for mocks and tests

---

## License

MIT
