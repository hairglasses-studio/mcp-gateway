package gateway

import (
	"errors"
	"sync"
	"time"

	"github.com/hairglasses-studio/mcp-gateway/internal/circuit"
)

// CircuitState represents the operational state of a circuit breaker.
type CircuitState = circuit.State

const (
	// StateClosed is the normal operating state: requests flow through.
	StateClosed = circuit.StateClosed
	// StateOpen means the circuit is tripped; requests are rejected immediately.
	StateOpen = circuit.StateOpen
	// StateHalfOpen is a probe state.
	StateHalfOpen = circuit.StateHalfOpen
)

// ErrCircuitOpen is returned when a call is rejected because the circuit is open.
var ErrCircuitOpen = errors.New("circuit breaker open")

// CircuitBreakerConfig holds tunable parameters for a CircuitBreaker.
type CircuitBreakerConfig struct {
	// FailureThreshold is the number of consecutive failures required to open
	// the circuit. Default: 5.
	FailureThreshold int
	// Timeout is how long the circuit stays open before entering half-open.
	// Default: 60s.
	Timeout time.Duration
	// HalfOpenMaxRequests is the maximum number of probe requests allowed in
	// half-open state before a decision is made. Default: 1.
	HalfOpenMaxRequests int
}

func (c *CircuitBreakerConfig) applyDefaults() {
	if c.FailureThreshold <= 0 {
		c.FailureThreshold = 5
	}
	if c.Timeout <= 0 {
		c.Timeout = 60 * time.Second
	}
	if c.HalfOpenMaxRequests <= 0 {
		c.HalfOpenMaxRequests = 1
	}
}

// CircuitBreakerStatus is a snapshot of circuit breaker state for observability.
type CircuitBreakerStatus struct {
	State            CircuitState
	Failures         int
	Successes        int
	HalfOpenRequests int
	LastStateChange  time.Time
}

// CircuitBreaker implements the circuit breaker pattern.
type CircuitBreaker struct {
	cfg     CircuitBreakerConfig
	breaker *circuit.Breaker
}

// NewCircuitBreaker creates a CircuitBreaker with the given configuration.
func NewCircuitBreaker(cfg CircuitBreakerConfig) *CircuitBreaker {
	cfg.applyDefaults()
	return &CircuitBreaker{
		cfg: cfg,
		breaker: circuit.MustNew(circuit.Config{
			FailureThreshold:    cfg.FailureThreshold,
			ResetTimeout:        cfg.Timeout,
			SuccessThreshold:    1,
			HalfOpenMaxRequests: cfg.HalfOpenMaxRequests,
		}),
	}
}

// Allow returns nil if the call should proceed, or ErrCircuitOpen if it should
// be rejected. Callers MUST call RecordSuccess or RecordFailure when done.
func (cb *CircuitBreaker) Allow() error {
	if cb == nil || cb.breaker == nil {
		return nil
	}
	if err := cb.breaker.Allow(); err != nil {
		if errors.Is(err, circuit.ErrOpen) {
			return ErrCircuitOpen
		}
		return err
	}
	return nil
}

// RecordSuccess records a successful call result.
func (cb *CircuitBreaker) RecordSuccess() {
	if cb == nil || cb.breaker == nil {
		return
	}
	cb.breaker.RecordSuccess()
}

// RecordFailure records a failed call result.
func (cb *CircuitBreaker) RecordFailure() {
	if cb == nil || cb.breaker == nil {
		return
	}
	cb.breaker.RecordFailure()
}

// Status returns an observability snapshot of the circuit breaker.
func (cb *CircuitBreaker) Status() CircuitBreakerStatus {
	if cb == nil || cb.breaker == nil {
		return CircuitBreakerStatus{State: StateClosed}
	}
	status := cb.breaker.Status()
	return CircuitBreakerStatus{
		State:            status.State,
		Failures:         status.Failures,
		Successes:        status.Successes,
		HalfOpenRequests: status.HalfOpenRequests,
		LastStateChange:  status.LastStateChange,
	}
}

// Reset forces the circuit breaker back to the closed state and clears all
// counters. Useful for manual recovery or testing.
func (cb *CircuitBreaker) Reset() {
	if cb == nil || cb.breaker == nil {
		return
	}
	cb.breaker.Reset()
}

// ProviderCircuitBreakers manages per-provider circuit breakers.
type ProviderCircuitBreakers struct {
	mu       sync.RWMutex
	breakers map[string]*CircuitBreaker
	cfg      CircuitBreakerConfig
}

// NewProviderCircuitBreakers creates circuit breakers for Claude, Gemini, and
// OpenAI with a shared configuration. Additional providers can be added via
// Register.
func NewProviderCircuitBreakers(cfg CircuitBreakerConfig) *ProviderCircuitBreakers {
	pcb := &ProviderCircuitBreakers{
		breakers: make(map[string]*CircuitBreaker),
		cfg:      cfg,
	}
	for _, p := range []string{"claude", "gemini", "openai"} {
		pcb.breakers[p] = NewCircuitBreaker(cfg)
	}
	return pcb
}

// Register adds a new named circuit breaker (or replaces an existing one).
func (p *ProviderCircuitBreakers) Register(name string, cfg CircuitBreakerConfig) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.breakers[name] = NewCircuitBreaker(cfg)
}

// Get returns the circuit breaker for the named provider.
// If the provider is unknown a new breaker with the default config is created.
func (p *ProviderCircuitBreakers) Get(name string) *CircuitBreaker {
	p.mu.RLock()
	cb, ok := p.breakers[name]
	p.mu.RUnlock()
	if ok {
		return cb
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cb, ok = p.breakers[name]; ok {
		return cb
	}
	cb = NewCircuitBreaker(p.cfg)
	p.breakers[name] = cb
	return cb
}

// Status returns a map of provider name -> CircuitBreakerStatus.
func (p *ProviderCircuitBreakers) Status() map[string]CircuitBreakerStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]CircuitBreakerStatus, len(p.breakers))
	for name, cb := range p.breakers {
		out[name] = cb.Status()
	}
	return out
}
