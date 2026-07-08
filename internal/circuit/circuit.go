package circuit

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// State is the operational state of a circuit breaker.
type State int

const (
	// StateClosed is the normal operating state. Calls pass through.
	StateClosed State = iota
	// StateOpen means the circuit is tripped and calls are rejected.
	StateOpen
	// StateHalfOpen is the recovery probing state.
	StateHalfOpen
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return fmt.Sprintf("unknown(%d)", int(s))
	}
}

// ErrOpen is returned when a call is rejected because the circuit is open.
var ErrOpen = errors.New("circuit breaker is open")

// Config holds tunable parameters for a circuit breaker.
type Config struct {
	// FailureThreshold is the number of consecutive failures required to open
	// the circuit. Must be >= 1.
	FailureThreshold int
	// ResetTimeout is how long the circuit remains open before probing.
	ResetTimeout time.Duration
	// SuccessThreshold is the number of half-open successes required to close
	// the circuit. Must be >= 1.
	SuccessThreshold int
	// HalfOpenMaxRequests limits concurrent/serial half-open probes. A value
	// <= 0 allows unlimited half-open requests.
	HalfOpenMaxRequests int
	// FailureWindow resets the consecutive failure count when failures are
	// spaced farther apart than this duration. A value <= 0 disables the window.
	FailureWindow time.Duration
	// Clock overrides time.Now for deterministic tests.
	Clock func() time.Time
}

// DefaultConfig returns production-safe defaults.
func DefaultConfig() Config {
	return Config{
		FailureThreshold: 5,
		ResetTimeout:     30 * time.Second,
		SuccessThreshold: 2,
	}
}

func (c Config) validate() error {
	if c.FailureThreshold < 1 {
		return fmt.Errorf("FailureThreshold must be >= 1, got %d", c.FailureThreshold)
	}
	if c.ResetTimeout <= 0 {
		return fmt.Errorf("ResetTimeout must be > 0, got %v", c.ResetTimeout)
	}
	if c.SuccessThreshold < 1 {
		return fmt.Errorf("SuccessThreshold must be >= 1, got %d", c.SuccessThreshold)
	}
	return nil
}

// Snapshot is a point-in-time copy of cumulative metrics.
type Snapshot struct {
	TotalCalls  int64 `json:"total_calls"`
	Successes   int64 `json:"successes"`
	Failures    int64 `json:"failures"`
	Rejections  int64 `json:"rejections"`
	Transitions int64 `json:"transitions"`
}

// Status is an observability snapshot of the current breaker state.
type Status struct {
	State            State
	Failures         int
	Successes        int
	HalfOpenRequests int
	LastFailure      time.Time
	OpenUntil        time.Time
	LastStateChange  time.Time
}

// Breaker implements the circuit breaker state machine.
type Breaker struct {
	mu sync.Mutex

	cfg   Config
	state State

	failures         int
	successes        int
	halfOpenRequests int

	lastFailure     time.Time
	openDeadline    time.Time
	lastStateChange time.Time

	totalCalls  int64
	totalOK     int64
	totalFailed int64
	rejections  int64
	transitions int64
}

// New creates a circuit breaker with the supplied configuration.
func New(cfg Config) (*Breaker, error) {
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid circuit breaker config: %w", err)
	}
	now := cfg.Clock()
	return &Breaker{
		cfg:             cfg,
		state:           StateClosed,
		lastStateChange: now,
	}, nil
}

// MustNew is like New but panics when the configuration is invalid.
func MustNew(cfg Config) *Breaker {
	cb, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return cb
}

// Allow returns nil when a call may proceed.
func (cb *Breaker) Allow() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.totalCalls++
	now := cb.now()

	switch cb.state {
	case StateClosed:
		return nil
	case StateOpen:
		if !now.Before(cb.openDeadline) {
			cb.setStateLocked(StateHalfOpen, now)
			cb.halfOpenRequests = 0
			return cb.allowHalfOpenLocked()
		}
		cb.rejections++
		return ErrOpen
	case StateHalfOpen:
		return cb.allowHalfOpenLocked()
	default:
		return nil
	}
}

// Execute runs fn if the circuit allows it and records the result.
func (cb *Breaker) Execute(fn func() error) error {
	if err := cb.Allow(); err != nil {
		return err
	}
	err := fn()
	if err == nil {
		cb.RecordSuccess()
	} else {
		cb.RecordFailure()
	}
	return err
}

// RecordSuccess records a successful call and may close a half-open circuit.
func (cb *Breaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.totalOK++
	cb.failures = 0
	cb.successes++

	switch cb.state {
	case StateClosed:
		return
	case StateHalfOpen:
		if cb.successes >= cb.cfg.SuccessThreshold {
			cb.setStateLocked(StateClosed, cb.now())
		}
	}
}

// RecordFailure records a failed call and may open the circuit.
func (cb *Breaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	now := cb.now()
	cb.totalFailed++
	cb.successes = 0

	switch cb.state {
	case StateClosed:
		if cb.cfg.FailureWindow > 0 && !cb.lastFailure.IsZero() && now.Sub(cb.lastFailure) > cb.cfg.FailureWindow {
			cb.failures = 0
		}
		cb.failures++
		cb.lastFailure = now
		if cb.failures >= cb.cfg.FailureThreshold {
			cb.setStateLocked(StateOpen, now)
		}
	case StateHalfOpen:
		cb.failures++
		cb.lastFailure = now
		cb.setStateLocked(StateOpen, now)
	case StateOpen:
		cb.failures++
		cb.lastFailure = now
	}
}

// Reset closes the circuit and clears current streak counters.
func (cb *Breaker) Reset() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state != StateClosed {
		cb.transitions++
	}
	cb.state = StateClosed
	cb.failures = 0
	cb.successes = 0
	cb.halfOpenRequests = 0
	cb.lastFailure = time.Time{}
	cb.openDeadline = time.Time{}
	cb.lastStateChange = cb.now()
}

// State returns the current state. An expired open circuit is reported as
// half-open without mutating metrics.
func (cb *Breaker) State() State {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.stateLocked(cb.now())
}

// Status returns current state and streak counters.
func (cb *Breaker) Status() Status {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return Status{
		State:            cb.stateLocked(cb.now()),
		Failures:         cb.failures,
		Successes:        cb.successes,
		HalfOpenRequests: cb.halfOpenRequests,
		LastFailure:      cb.lastFailure,
		OpenUntil:        cb.openDeadline,
		LastStateChange:  cb.lastStateChange,
	}
}

// Snapshot returns cumulative metrics.
func (cb *Breaker) Snapshot() Snapshot {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return Snapshot{
		TotalCalls:  cb.totalCalls,
		Successes:   cb.totalOK,
		Failures:    cb.totalFailed,
		Rejections:  cb.rejections,
		Transitions: cb.transitions,
	}
}

func (cb *Breaker) allowHalfOpenLocked() error {
	if cb.cfg.HalfOpenMaxRequests > 0 && cb.halfOpenRequests >= cb.cfg.HalfOpenMaxRequests {
		cb.rejections++
		return ErrOpen
	}
	cb.halfOpenRequests++
	return nil
}

func (cb *Breaker) stateLocked(now time.Time) State {
	if cb.state == StateOpen && !now.Before(cb.openDeadline) {
		return StateHalfOpen
	}
	return cb.state
}

func (cb *Breaker) setStateLocked(target State, now time.Time) {
	if cb.state == target {
		return
	}
	cb.transitions++
	cb.state = target
	cb.lastStateChange = now

	switch target {
	case StateClosed:
		cb.failures = 0
		cb.successes = 0
		cb.halfOpenRequests = 0
		cb.openDeadline = time.Time{}
	case StateOpen:
		cb.openDeadline = now.Add(cb.cfg.ResetTimeout)
		cb.successes = 0
		cb.halfOpenRequests = 0
	case StateHalfOpen:
		cb.successes = 0
	}
}

func (cb *Breaker) now() time.Time {
	if cb.cfg.Clock == nil {
		return time.Now()
	}
	return cb.cfg.Clock()
}
