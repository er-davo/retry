package retry_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/er-davo/retry"
)

func ExampleNew() {
	r := retry.New(
		retry.WithMaxAttempts(3),
		retry.WithBackoff(retry.FixedBackoff{Interval: time.Millisecond}),
	)

	attempts := 0
	err := r.Do(context.Background(), func(attempt int) error {
		attempts++
		if attempt < 2 {
			return errors.New("temporary failure")
		}
		return nil
	})

	fmt.Println(err, attempts)
	// Output: <nil> 3
}

func ExampleNewUnretryableError() {
	errPermanent := errors.New("invalid input")

	r := retry.New(
		retry.WithMaxAttempts(5),
		retry.WithBackoff(retry.FixedBackoff{Interval: time.Millisecond}),
	)

	attempts := 0
	err := r.Do(context.Background(), func(int) error {
		attempts++
		return retry.NewUnretryableError(errPermanent)
	})

	fmt.Println(attempts, retry.IsUnretryable(err), errors.Is(err, errPermanent))
	// Output: 1 true true
}
