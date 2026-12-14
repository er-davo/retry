package retry

import (
	"math"
	"testing"
	"time"
)

func inRange(t *testing.T, got, expected time.Duration, jitter float64) {
	t.Helper()
	min := float64(expected) * (1 - jitter)
	max := float64(expected) * (1 + jitter)
	if float64(got) < min || float64(got) > max {
		t.Errorf("got %v, expected within [%v, %v]", got, time.Duration(min), time.Duration(max))
	}
}

func assertCappedJitter(t *testing.T, next func() time.Duration, lower, upper time.Duration) {
	t.Helper()
	var minSeen, maxSeen time.Duration
	for i := 0; i < 200; i++ {
		got := next()
		if got < lower || got > upper {
			t.Fatalf("got %v, expected within [%v, %v]", got, lower, upper)
		}
		if i == 0 || got < minSeen {
			minSeen = got
		}
		if i == 0 || got > maxSeen {
			maxSeen = got
		}
	}
	if minSeen == maxSeen {
		t.Errorf("expected jittered delay to vary, always got %v", minSeen)
	}
}

func TestFixedBackoff(t *testing.T) {
	t.Run("no jitter", func(t *testing.T) {
		b := FixedBackoff{Interval: time.Second, Jitter: 0}
		got := b.Next(5)
		if got != time.Second {
			t.Errorf("expected 1s, got %v", got)
		}
	})

	t.Run("with jitter", func(t *testing.T) {
		b := FixedBackoff{Interval: time.Second, Jitter: 0.2}
		got := b.Next(3)
		inRange(t, got, time.Second, 0.2)
	})

	t.Run("negative interval", func(t *testing.T) {
		b := FixedBackoff{Interval: -time.Second, Jitter: 0.2}
		if got := b.Next(0); got != 0 {
			t.Errorf("expected 0, got %v", got)
		}
	})
}

func TestLinearBackoff(t *testing.T) {
	t.Run("no jitter", func(t *testing.T) {
		b := LinearBackoff{Base: time.Second, Step: 500 * time.Millisecond, Max: 3 * time.Second, Jitter: 0}
		tests := []struct {
			attempt int
			want    time.Duration
		}{
			{0, 1 * time.Second},
			{1, 1500 * time.Millisecond},
			{2, 2 * time.Second},
			{10, 3 * time.Second}, // capped by Max
		}

		for _, tt := range tests {
			got := b.Next(tt.attempt)
			if got != tt.want {
				t.Errorf("attempt %d: expected %v, got %v", tt.attempt, tt.want, got)
			}
		}
	})

	t.Run("with jitter", func(t *testing.T) {
		b := LinearBackoff{Base: time.Second, Step: time.Second, Max: 5 * time.Second, Jitter: 0.1}
		got := b.Next(2) // expected 3s ±10%
		inRange(t, got, 3*time.Second, 0.1)
	})

	t.Run("jitter is preserved at max", func(t *testing.T) {
		b := LinearBackoff{Base: time.Second, Step: time.Second, Max: 3 * time.Second, Jitter: 0.2}
		assertCappedJitter(t, func() time.Duration {
			return b.Next(10)
		}, 2400*time.Millisecond, 3*time.Second)
	})

	t.Run("overflow is capped", func(t *testing.T) {
		maxInt := int(^uint(0) >> 1)
		if got := (LinearBackoff{Base: time.Second, Step: time.Second}).Next(maxInt); got != maxDuration {
			t.Errorf("expected %v, got %v", maxDuration, got)
		}

		b := LinearBackoff{Base: time.Second, Step: time.Second, Max: 5 * time.Second}
		if got := b.Next(maxInt); got != 5*time.Second {
			t.Errorf("expected 5s, got %v", got)
		}
	})

	t.Run("invalid values", func(t *testing.T) {
		b := LinearBackoff{Base: -time.Second, Step: -time.Second, Max: -time.Second}
		if got := b.Next(-5); got != 0 {
			t.Errorf("expected 0, got %v", got)
		}
	})
}

func TestExponentialBackoff(t *testing.T) {
	t.Run("no jitter", func(t *testing.T) {
		b := ExponentialBackoff{Base: time.Second, Factor: 2, Max: 10 * time.Second, Jitter: 0}
		tests := []struct {
			attempt int
			want    time.Duration
		}{
			{0, 1 * time.Second},
			{1, 2 * time.Second},
			{2, 4 * time.Second},
			{3, 8 * time.Second},
			{4, 10 * time.Second}, // capped by Max
		}

		for _, tt := range tests {
			got := b.Next(tt.attempt)
			if got != tt.want {
				t.Errorf("attempt %d: expected %v, got %v", tt.attempt, tt.want, got)
			}
		}
	})

	t.Run("with jitter", func(t *testing.T) {
		b := ExponentialBackoff{Base: time.Second, Factor: 2, Max: 0, Jitter: 0.2}
		got := b.Next(2) // expected 4s ±20%
		inRange(t, got, 4*time.Second, 0.2)
	})

	t.Run("jitter is preserved at max", func(t *testing.T) {
		b := ExponentialBackoff{Base: time.Second, Factor: 2, Max: 5 * time.Second, Jitter: 0.5}
		assertCappedJitter(t, func() time.Duration {
			return b.Next(5)
		}, 2500*time.Millisecond, 5*time.Second)
	})

	t.Run("overflow is capped", func(t *testing.T) {
		b := ExponentialBackoff{Base: time.Second, Factor: 2}
		if got := b.Next(1000); got != maxDuration {
			t.Errorf("expected %v, got %v", maxDuration, got)
		}

		bj := ExponentialBackoff{Base: time.Second, Factor: 2, Jitter: 0.2}
		if got := bj.Next(1000); got <= 0 || got > maxDuration {
			t.Errorf("expected duration in (0, %v], got %v", maxDuration, got)
		}

		bmax := ExponentialBackoff{Base: maxDuration, Factor: 1}
		if got := bmax.Next(0); got != maxDuration {
			t.Errorf("expected %v, got %v", maxDuration, got)
		}
	})

	t.Run("invalid factor", func(t *testing.T) {
		for _, factor := range []float64{-2, 0, math.NaN()} {
			b := ExponentialBackoff{Base: time.Second, Factor: factor}
			if got := b.Next(1); got != time.Second {
				t.Errorf("factor %v: expected 1s, got %v", factor, got)
			}
		}
	})

	t.Run("invalid values", func(t *testing.T) {
		b := ExponentialBackoff{Base: -time.Second, Factor: 2, Max: -time.Second, Jitter: math.NaN()}
		if got := b.Next(-5); got != 0 {
			t.Errorf("expected 0, got %v", got)
		}
	})
}

func TestAddJitter(t *testing.T) {
	t.Run("no jitter", func(t *testing.T) {
		got := addJitter(time.Second, 0)
		if got != time.Second {
			t.Errorf("expected 1s, got %v", got)
		}
	})

	t.Run("invalid jitter >=1", func(t *testing.T) {
		got := addJitter(time.Second, 1)
		if got != time.Second {
			t.Errorf("expected 1s, got %v", got)
		}
	})

	t.Run("valid jitter", func(t *testing.T) {
		got := addJitter(100*time.Millisecond, 0.5)
		if got < 50*time.Millisecond || got > 150*time.Millisecond {
			t.Errorf("expected within [50ms, 150ms], got %v", got)
		}
	})

	t.Run("NaN jitter disabled", func(t *testing.T) {
		got := addJitter(time.Second, math.NaN())
		if got != time.Second {
			t.Errorf("expected 1s, got %v", got)
		}
	})

	t.Run("negative duration", func(t *testing.T) {
		got := addJitter(-time.Second, 0.5)
		if got != 0 {
			t.Errorf("expected 0, got %v", got)
		}
	})

	t.Run("overflow capped", func(t *testing.T) {
		got := addJitter(maxDuration, 0.5)
		if got <= 0 || got > maxDuration {
			t.Errorf("expected duration in (0, %v], got %v", maxDuration, got)
		}
	})
}
