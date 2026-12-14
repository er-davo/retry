package retry

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errAlwaysFail = errors.New("always fail")
	errCustom     = errors.New("custom error")
)

type countingBackoff struct {
	mu    sync.Mutex
	delay time.Duration
	calls []int
}

func (b *countingBackoff) Next(attempt int) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, attempt)
	return b.delay
}

func (b *countingBackoff) attempts() []int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]int(nil), b.calls...)
}

func TestRetrier_Do(t *testing.T) {
	tests := []struct {
		name       string
		opts       []RetryOption
		fn         AttemptFunc
		ctx        func() context.Context
		wantErr    error
		wantErrMsg string
		wantCalls  int
	}{
		{
			name: "success first try",
			opts: []RetryOption{WithMaxAttempts(3)},
			fn: func(attempt int) error {
				return nil
			},
			ctx:       context.Background,
			wantErr:   nil,
			wantCalls: 1,
		},
		{
			name: "success after retries",
			opts: []RetryOption{WithMaxAttempts(5), WithBackoff(FixedBackoff{Interval: time.Millisecond})},
			fn: func(attempt int) error {
				if attempt < 2 {
					return errAlwaysFail
				}
				return nil
			},
			ctx:       context.Background,
			wantErr:   nil,
			wantCalls: 3,
		},
		{
			name: "all attempts failed",
			opts: []RetryOption{WithMaxAttempts(3), WithBackoff(FixedBackoff{Interval: time.Millisecond})},
			fn: func(attempt int) error {
				return errAlwaysFail
			},
			ctx:        context.Background,
			wantErrMsg: "all attempts failed after 3 attempts: always fail",
			wantCalls:  3,
		},
		{
			name: "non-retryable error",
			opts: []RetryOption{
				WithMaxAttempts(5),
				WithIsRetryableFunc(func(err error) bool { return false }),
			},
			fn: func(attempt int) error {
				return errCustom
			},
			ctx:        context.Background,
			wantErrMsg: "unretryable error: custom error",
			wantCalls:  1,
		},
		{
			name: "context canceled",
			opts: []RetryOption{WithMaxAttempts(5), WithBackoff(FixedBackoff{Interval: time.Millisecond})},
			fn: func(attempt int) error {
				return errAlwaysFail
			},
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
		},
		{
			name: "context timeout",
			opts: []RetryOption{WithMaxAttempts(10), WithBackoff(FixedBackoff{Interval: 20 * time.Millisecond})},
			fn: func(attempt int) error {
				return errAlwaysFail
			},
			ctx: func() context.Context {
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				t.Cleanup(cancel)
				return ctx
			},
			wantErr: context.DeadlineExceeded,
		},
		{
			name: "infinite attempts until success",
			opts: []RetryOption{WithMaxAttempts(0), WithBackoff(FixedBackoff{Interval: time.Millisecond})},
			fn: func(attempt int) error {
				if attempt < 4 {
					return errAlwaysFail
				}
				return nil
			},
			ctx:       context.Background,
			wantErr:   nil,
			wantCalls: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			wrappedFn := func(attempt int) error {
				calls++
				return tt.fn(attempt)
			}

			ctx := tt.ctx()
			r := New(tt.opts...)
			err := r.Do(ctx, wrappedFn)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr, "unexpected error")
			} else if tt.wantErrMsg != "" {
				require.Error(t, err)
				assert.EqualError(t, err, tt.wantErrMsg)
			} else {
				assert.NoError(t, err)
			}

			if tt.wantCalls > 0 {
				assert.Equal(t, tt.wantCalls, calls)
			}
		})
	}
}

func TestRetrier_Do_ExhaustedError(t *testing.T) {
	err := New(
		WithMaxAttempts(3),
		WithBackoff(FixedBackoff{Interval: 0}),
	).Do(context.Background(), func(int) error {
		return errAlwaysFail
	})

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExhausted)
	assert.ErrorIs(t, err, errAlwaysFail)

	var exhausted *ExhaustedError
	require.ErrorAs(t, err, &exhausted)
	assert.Equal(t, 3, exhausted.Attempts)
	assert.ErrorIs(t, exhausted.LastErr, errAlwaysFail)
}

func TestRetrier_Do_NoBackoffAfterFinalAttempt(t *testing.T) {
	tests := []struct {
		name         string
		maxAttempts  int
		wantCalls    int
		wantBackoffs int
	}{
		{name: "single attempt", maxAttempts: 1, wantCalls: 1, wantBackoffs: 0},
		{name: "three attempts", maxAttempts: 3, wantCalls: 3, wantBackoffs: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backoff := &countingBackoff{delay: 0}
			calls := 0

			err := New(
				WithMaxAttempts(tt.maxAttempts),
				WithBackoff(backoff),
			).Do(context.Background(), func(int) error {
				calls++
				return errAlwaysFail
			})

			require.Error(t, err)
			assert.ErrorIs(t, err, ErrExhausted)
			assert.Equal(t, tt.wantCalls, calls)
			var wantAttempts []int
			for i := 0; i < tt.wantBackoffs; i++ {
				wantAttempts = append(wantAttempts, i)
			}
			assert.Equal(t, wantAttempts, backoff.attempts())
		})
	}
}

func TestRetrier_Do_NegativeMaxAttempts(t *testing.T) {
	backoff := &countingBackoff{}
	calls := 0

	err := New(
		WithMaxAttempts(-5),
		WithBackoff(backoff),
	).Do(context.Background(), func(int) error {
		calls++
		return errAlwaysFail
	})

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExhausted)
	assert.Equal(t, 1, calls)
	assert.Empty(t, backoff.attempts())
}

func TestRetrier_Do_ContextCanceledDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	calls := 0
	err := New(
		WithMaxAttempts(3),
		WithBackoff(FixedBackoff{Interval: time.Hour}),
	).Do(ctx, func(int) error {
		calls++
		cancel()
		return errAlwaysFail
	})

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, calls)
}
