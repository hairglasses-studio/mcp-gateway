package circuit

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

var errTestFailure = errors.New("test failure")

func testClock(start time.Time) (func() time.Time, func(time.Duration)) {
	var current atomic.Value
	current.Store(start)
	return func() time.Time {
			return current.Load().(time.Time)
		}, func(d time.Duration) {
			current.Store(current.Load().(time.Time).Add(d))
		}
}

func TestBreakerLifecycleWithSuccessThreshold(t *testing.T) {
	now, advance := testClock(time.Unix(100, 0))
	cb := MustNew(Config{
		FailureThreshold: 2,
		ResetTimeout:     time.Second,
		SuccessThreshold: 2,
		Clock:            now,
	})

	for range 2 {
		if err := cb.Execute(func() error { return errTestFailure }); !errors.Is(err, errTestFailure) {
			t.Fatalf("Execute failure = %v, want %v", err, errTestFailure)
		}
	}
	if got := cb.State(); got != StateOpen {
		t.Fatalf("state = %s, want open", got)
	}

	advance(2 * time.Second)
	if got := cb.State(); got != StateHalfOpen {
		t.Fatalf("state after timeout = %s, want half-open", got)
	}
	if err := cb.Execute(func() error { return nil }); err != nil {
		t.Fatalf("first half-open success: %v", err)
	}
	if got := cb.State(); got != StateHalfOpen {
		t.Fatalf("state after one success = %s, want half-open", got)
	}
	if err := cb.Execute(func() error { return nil }); err != nil {
		t.Fatalf("second half-open success: %v", err)
	}
	if got := cb.State(); got != StateClosed {
		t.Fatalf("state after threshold success = %s, want closed", got)
	}
}

func TestBreakerHalfOpenMaxRequests(t *testing.T) {
	now, advance := testClock(time.Unix(100, 0))
	cb := MustNew(Config{
		FailureThreshold:    1,
		ResetTimeout:        time.Second,
		SuccessThreshold:    1,
		HalfOpenMaxRequests: 1,
		Clock:               now,
	})

	_ = cb.Execute(func() error { return errTestFailure })
	advance(2 * time.Second)

	if err := cb.Allow(); err != nil {
		t.Fatalf("first half-open Allow() = %v, want nil", err)
	}
	if err := cb.Allow(); !errors.Is(err, ErrOpen) {
		t.Fatalf("second half-open Allow() = %v, want ErrOpen", err)
	}
	if got := cb.Snapshot().Rejections; got != 1 {
		t.Fatalf("rejections = %d, want 1", got)
	}
}

func TestBreakerFailureWindowResetsStreak(t *testing.T) {
	now, advance := testClock(time.Unix(100, 0))
	cb := MustNew(Config{
		FailureThreshold: 3,
		ResetTimeout:     time.Second,
		SuccessThreshold: 1,
		FailureWindow:    time.Second,
		Clock:            now,
	})

	for range 2 {
		_ = cb.Execute(func() error { return errTestFailure })
	}
	advance(2 * time.Second)
	_ = cb.Execute(func() error { return errTestFailure })

	if got := cb.State(); got != StateClosed {
		t.Fatalf("state = %s, want closed after window reset", got)
	}
	if got := cb.Status().Failures; got != 1 {
		t.Fatalf("failure streak = %d, want 1", got)
	}
}

func TestStateString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state State
		want  string
	}{
		{StateClosed, "closed"},
		{StateOpen, "open"},
		{StateHalfOpen, "half-open"},
		{State(99), "unknown(99)"},
		{State(-1), "unknown(-1)"},
	}
	for _, tc := range tests {
		if got := tc.state.String(); got != tc.want {
			t.Errorf("State(%d).String() = %q, want %q", int(tc.state), got, tc.want)
		}
	}
}

func TestDefaultConfig(t *testing.T) {
	t.Parallel()
	cfg := DefaultConfig()
	if cfg.FailureThreshold != 5 {
		t.Errorf("FailureThreshold = %d, want 5", cfg.FailureThreshold)
	}
	if cfg.ResetTimeout != 30*time.Second {
		t.Errorf("ResetTimeout = %v, want 30s", cfg.ResetTimeout)
	}
	if cfg.SuccessThreshold != 2 {
		t.Errorf("SuccessThreshold = %d, want 2", cfg.SuccessThreshold)
	}
	// DefaultConfig must be valid — New must not return an error.
	_, err := New(cfg)
	if err != nil {
		t.Errorf("New(DefaultConfig()) returned unexpected error: %v", err)
	}
}

func TestConfigValidateErrors(t *testing.T) {
	t.Parallel()
	base := Config{
		FailureThreshold: 1,
		ResetTimeout:     time.Second,
		SuccessThreshold: 1,
	}
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "zero FailureThreshold",
			mutate: func(c *Config) { c.FailureThreshold = 0 },
		},
		{
			name:   "negative FailureThreshold",
			mutate: func(c *Config) { c.FailureThreshold = -1 },
		},
		{
			name:   "zero ResetTimeout",
			mutate: func(c *Config) { c.ResetTimeout = 0 },
		},
		{
			name:   "negative ResetTimeout",
			mutate: func(c *Config) { c.ResetTimeout = -time.Second },
		},
		{
			name:   "zero SuccessThreshold",
			mutate: func(c *Config) { c.SuccessThreshold = 0 },
		},
		{
			name:   "negative SuccessThreshold",
			mutate: func(c *Config) { c.SuccessThreshold = -1 },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := base
			tc.mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Errorf("New() with %s: expected error, got nil", tc.name)
			}
		})
	}
}

func TestMustNewPanicsOnInvalidConfig(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustNew with invalid config should have panicked")
		}
	}()
	MustNew(Config{
		FailureThreshold: 0, // invalid
		ResetTimeout:     time.Second,
		SuccessThreshold: 1,
	})
}

func TestReset(t *testing.T) {
	t.Parallel()
	now, advance := testClock(time.Unix(100, 0))
	cb := MustNew(Config{
		FailureThreshold: 2,
		ResetTimeout:     time.Second,
		SuccessThreshold: 1,
		Clock:            now,
	})

	// Trip the circuit open.
	for range 2 {
		_ = cb.Execute(func() error { return errTestFailure })
	}
	if got := cb.State(); got != StateOpen {
		t.Fatalf("state = %s, want open before Reset", got)
	}

	// Reset from open: transition counter should increment.
	snapBefore := cb.Snapshot()
	cb.Reset()

	if got := cb.State(); got != StateClosed {
		t.Fatalf("state after Reset() = %s, want closed", got)
	}
	snapAfter := cb.Snapshot()
	if snapAfter.Transitions != snapBefore.Transitions+1 {
		t.Errorf("transitions after Reset() from open: got %d, want %d",
			snapAfter.Transitions, snapBefore.Transitions+1)
	}

	// Streak counters must be cleared.
	st := cb.Status()
	if st.Failures != 0 {
		t.Errorf("Failures after Reset() = %d, want 0", st.Failures)
	}
	if st.Successes != 0 {
		t.Errorf("Successes after Reset() = %d, want 0", st.Successes)
	}
	if st.HalfOpenRequests != 0 {
		t.Errorf("HalfOpenRequests after Reset() = %d, want 0", st.HalfOpenRequests)
	}
	if !st.LastFailure.IsZero() {
		t.Errorf("LastFailure after Reset() = %v, want zero", st.LastFailure)
	}

	// A second Reset() from closed must NOT increment the transition counter.
	snapBefore2 := cb.Snapshot()
	cb.Reset()
	snapAfter2 := cb.Snapshot()
	if snapAfter2.Transitions != snapBefore2.Transitions {
		t.Errorf("transitions after no-op Reset(): got %d, want %d (no change)",
			snapAfter2.Transitions, snapBefore2.Transitions)
	}

	// The circuit must remain functional after Reset: fail→open again.
	for range 2 {
		_ = cb.Execute(func() error { return errTestFailure })
	}
	if got := cb.State(); got != StateOpen {
		t.Fatalf("state after re-tripping = %s, want open", got)
	}

	// Reset from half-open also counts as a transition.
	advance(2 * time.Second)
	_ = cb.Allow() // move to half-open
	cb.Reset()
	if got := cb.State(); got != StateClosed {
		t.Fatalf("state after Reset() from half-open = %s, want closed", got)
	}
}
