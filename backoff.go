package retry

import (
	"math"
	"math/rand/v2"
	"time"
)

const maxDuration = time.Duration(1<<63 - 1)

// Backoff defines a strategy for calculating delay durations
// between retry attempts.
type Backoff interface {
	// Next returns the duration to wait before the next retry attempt.
	// The attempt parameter is zero-based (first retry = attempt 0).
	Next(attempt int) time.Duration
}

// FixedBackoff implements a constant delay between attempts.
//
// Interval defines the base delay duration.
// Jitter adds a random variation in the range [-Jitter, +Jitter]
// as a fraction of Interval (e.g. 0.2 = ±20%).
type FixedBackoff struct {
	Interval time.Duration
	Jitter   float64
}

// Next returns a constant delay with optional jitter applied.
// Negative intervals are treated as zero.
func (f FixedBackoff) Next(attempt int) time.Duration {
	return applyJitter(f.Interval, f.Jitter, 0)
}

// LinearBackoff increases the delay linearly with each attempt.
//
// Base is the initial delay.
// Step is added for each subsequent attempt.
// Max caps the maximum delay (0 means no limit).
// Jitter adds a random variation as a fraction of the computed delay.
type LinearBackoff struct {
	Base   time.Duration
	Step   time.Duration
	Max    time.Duration
	Jitter float64
}

// Next returns a linearly increasing delay with optional max cap and jitter.
// Negative base, step, max and attempt values are treated as zero (negative
// max disables the cap). The result never overflows or exceeds Max.
func (l LinearBackoff) Next(attempt int) time.Duration {
	base := max(l.Base, 0)
	step := max(l.Step, 0)
	if attempt < 0 {
		attempt = 0
	}

	limit := maxDuration
	if l.Max > 0 && l.Max < limit {
		limit = l.Max
	}

	d := base
	if step > 0 && attempt > 0 && base < limit {
		if int64(attempt) > int64(limit-base)/int64(step) {
			d = limit
		} else {
			d = base + time.Duration(attempt)*step
		}
	}

	return applyJitter(d, l.Jitter, l.Max)
}

// ExponentialBackoff increases the delay exponentially with each attempt.
//
// Base is the initial delay.
// Factor is the exponential multiplier (e.g. 2.0).
// Max caps the maximum delay (0 means no limit).
// Jitter adds a random variation as a fraction of the computed delay.
type ExponentialBackoff struct {
	Base   time.Duration
	Factor float64
	Max    time.Duration
	Jitter float64
}

// Next returns an exponentially increasing delay with optional max cap and jitter.
// Negative base, max and attempt values are treated as zero (negative max
// disables the cap). Non-positive or NaN factors fall back to 1. The result
// never overflows or exceeds Max.
func (e ExponentialBackoff) Next(attempt int) time.Duration {
	base := max(e.Base, 0)
	factor := e.Factor
	if math.IsNaN(factor) || factor <= 0 {
		factor = 1
	}
	if attempt < 0 {
		attempt = 0
	}

	limit := maxDuration
	if e.Max > 0 && e.Max < limit {
		limit = e.Max
	}

	d := float64(base) * math.Pow(factor, float64(attempt))
	if math.IsNaN(d) || d < 0 {
		return applyJitter(0, e.Jitter, e.Max)
	}
	if math.IsInf(d, 1) || d >= float64(limit) {
		return applyJitter(limit, e.Jitter, e.Max)
	}

	return applyJitter(time.Duration(d), e.Jitter, e.Max)
}

// applyJitter caps d at maxDelay, applies jitter, and caps it again so the
// returned duration stays non-negative and never exceeds the configured max.
func applyJitter(d time.Duration, jitter float64, maxDelay time.Duration) time.Duration {
	d = clampDuration(d, maxDelay)
	d = addJitter(d, jitter)
	return clampDuration(d, maxDelay)
}

func clampDuration(d, maxDelay time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	if maxDelay > 0 && d > maxDelay {
		return maxDelay
	}
	return d
}

// addJitter applies random jitter to a duration.
// Jitter must be in the range (0, 1). Values outside this range
// disable jitter and return the original duration.
func addJitter(d time.Duration, jitter float64) time.Duration {
	if d <= 0 {
		return 0
	}
	if math.IsNaN(jitter) || jitter <= 0 || jitter >= 1 {
		return d
	}
	delta := (rand.Float64()*2 - 1) * jitter
	value := float64(d) * (1 + delta)
	if value <= 0 {
		return 0
	}
	if value >= float64(maxDuration) {
		return maxDuration
	}
	return time.Duration(value)
}
