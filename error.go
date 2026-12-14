package retry

import (
	"errors"
	"fmt"
)

// ErrExhausted is a sentinel error reported when all retry attempts fail.
var ErrExhausted = errors.New("retry attempts exhausted")

// ExhaustedError reports that all configured attempts failed.
// The last attempt error is preserved and can be accessed with errors.Is,
// errors.As, or by unwrapping the error.
type ExhaustedError struct {
	Attempts int
	LastErr  error
}

// Error implements the error interface.
func (e *ExhaustedError) Error() string {
	return fmt.Sprintf("all attempts failed after %d attempts: %v", e.Attempts, e.LastErr)
}

// Unwrap returns the error from the last attempt.
func (e *ExhaustedError) Unwrap() error { return e.LastErr }

// Is reports whether target is ErrExhausted.
func (e *ExhaustedError) Is(target error) bool { return target == ErrExhausted }

// IsUnretryable reports whether the error is marked as unretryable.
func IsUnretryable(err error) bool {
	var e *UnretryableError
	return errors.As(err, &e)
}

// UnretryableError marks an error as non-retryable.
//
// When this error is returned (directly or wrapped) from an AttemptFunc,
// the retry mechanism stops immediately and returns it to the caller without
// retrying. A Retrier also wraps an attempt error in UnretryableError when
// its IsRetryableFunc reports that the error is not retryable.
//
// The original cause is preserved and can be accessed via errors.Unwrap,
// errors.Is, or errors.As.
type UnretryableError struct {
	err error
}

// NewUnretryableError marks err as non-retryable. It returns nil if err is nil
// and leaves an already marked error unchanged.
func NewUnretryableError(err error) error {
	if err == nil {
		return nil
	}
	if IsUnretryable(err) {
		return err
	}
	return &UnretryableError{err: err}
}

// Error implements the error interface.
func (e *UnretryableError) Error() string { return fmt.Sprintf("unretryable error: %v", e.err) }

// Unwrap returns the original non-retryable error.
func (e *UnretryableError) Unwrap() error { return e.err }
