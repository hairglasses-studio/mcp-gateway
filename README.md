# mcp-gateway

[![ci](https://github.com/hairglasses-studio/mcp-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/hairglasses-studio/mcp-gateway/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/hairglasses-studio/mcp-gateway.svg)](https://pkg.go.dev/github.com/hairglasses-studio/mcp-gateway) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> **[DEPRECATED / SUPERSEDED]:** Standalone `mcp-gateway` is deprecated and superseded by `mcpkit` (`pkg/gateway`). Retained for compatibility and reference only.

A production-shaped JSON-RPC reverse-proxy gateway for [MCP](https://modelcontextprotocol.io)
(Model Context Protocol) servers. It routes incoming tool calls to backend
MCP servers by tool namespace, wrapping every request in a composable
functional-options middleware chain: **audit → auth → rate-limit → route**,
with a circuit breaker available for wrapping outbound calls to flaky
backends.

The core package has zero non-stdlib dependencies. The one included example
pulls in [`mark3labs/mcp-go`](https://github.com/mark3labs/mcp-go) to stand
up a real MCP server behind the gateway.

## Why

Fronting several MCP servers behind one address means every one of them
needs auth, rate limiting, and audit logging — and typically some way to
stop hammering a backend that's already failing. `mcp-gateway` gives you
that as a small, dependency-light HTTP reverse proxy you can embed directly
in a Go binary, rather than a heavyweight service mesh.

## Features

- **Namespace-based JSON-RPC routing** — register a backend URL per tool
  namespace; the gateway inspects the JSON-RPC `method` field and forwards
  matching calls untouched. Supports `namespace.tool` and `namespace/tool`
  out of the box, plus an optional configurable `prefix_namespace_tool`
  format via `WithMethodPrefix`.
- **Functional-options middleware chain** — `WithAuth`, `WithAudit`,
  `WithRateLimiter` compose in a fixed, documented order
  (audit is outermost, routing is innermost).
- **Auth** — API key (`X-API-Key`) or JWT bearer token (HMAC-SHA256,
  expiry-checked) authentication middleware.
- **Audit logging** — structured (`log/slog`) request logging with
  automatic API key masking and body-prefix capture, safe to point at
  stdout or any `io.Writer`.
- **Rate limiting** — per-key token bucket limiter.
- **Request dedup** — coalesces concurrent identical in-flight calls
  (by method + argument hash) into a single upstream call.
- **Bounded concurrency** — a counting semaphore for capping concurrent
  handler executions.
- **Circuit breaker** — a reusable `circuit.Breaker` state machine
  (closed / open / half-open) in `internal/circuit`, plus a
  `gateway.CircuitBreaker` convenience wrapper with per-provider presets
  (e.g. one breaker each for multiple upstream LLM providers) via
  `ProviderCircuitBreakers`.
- **Non-MCP traffic falls through** — anything that isn't a routable
  JSON-RPC call (health checks, a directly-mounted MCP server, static
  routes, ...) is served by an ordinary `http.ServeMux`, registered via
  `Gateway.Handle`, and still passes through the full middleware chain.

## Install

```sh
go get github.com/hairglasses-studio/mcp-gateway
```

## Usage

```go
auth := gateway.NewAuth(nil) // nil jwtKey disables JWT auth
auth.AddKey("some-api-key")

gw := gateway.NewGateway(
    gateway.WithAudit(gateway.NewAuditLogger(os.Stdout)),
    gateway.WithAuth(auth),
    gateway.WithRateLimiter(gateway.NewRateLimiter(10, 20)), // 10 req/s, burst 20
)

backendURL, _ := url.Parse("http://localhost:9001")
gw.RegisterBackend("session", backendURL)

// Anything not matched by JSON-RPC namespace routing falls through here.
gw.Handle("/healthz", healthHandler)

log.Fatal(gw.ListenAndServe(":8080"))
```

A JSON-RPC POST with `"method":"session.list"` (or `"session/list"`, or —
if `WithMethodPrefix` is set — `"myapp_session_list"`) is proxied verbatim
to the registered `session` backend. Everything else falls through to the
local mux.

## Example

`examples/basic` wires up two backends behind one gateway and exercises
the full middleware chain, including a rejected unauthenticated call:

```sh
go run ./examples/basic
```

It:

1. registers a plain JSON-RPC backend under the `session` namespace and
   calls it via namespace routing;
2. mounts a real `mark3labs/mcp-go` MCP server directly on the gateway's
   mux at `/mcp` and drives it with the `mcp-go` client (`initialize` →
   `tools/call`);
3. shows a request without an API key being rejected by the auth
   middleware with a `401`.

## Middleware chain order

`buildHandler` composes middleware in this fixed order, outermost first:

```
Audit → Auth → RateLimit → route (namespace dispatch / local mux)
```

Each layer is only installed if its corresponding `With*` option was
supplied; omitted layers are skipped entirely rather than becoming no-ops,
so an unconfigured gateway has no auth/rate-limit overhead.

## Package layout

- `gateway.go` / `auth.go` / `audit.go` / `ratelimit.go` / `dedup.go` /
  `semaphore.go` / `schema.go` / `circuit.go` — the `gateway` package
  (repo root).
- `internal/circuit` — the underlying circuit breaker state machine
  (closed / open / half-open), with no dependency on `gateway` and no
  external dependencies. Wrapped by `gateway.CircuitBreaker` for
  provider-scoped use.

## Status

This is an extraction of a gateway that has run in production as part of a
larger internal system. It is offered here as a small, focused building
block — read the source, it's under 1,500 lines including the circuit
breaker.

## Related

Part of a set of small Go packages for running fleets of coding agents:

- [hook-runner](https://github.com/hairglasses-studio/hook-runner): governed hook execution for agent tool use
- [agent-patterns](https://github.com/hairglasses-studio/agent-patterns): multi-agent coordination primitives
- [durable-recovery](https://github.com/hairglasses-studio/durable-recovery): crash recovery and resume for agent sessions
- [leasequeue](https://github.com/hairglasses-studio/leasequeue): crash-safe work leases with fencing tokens
- [worktree-isolate](https://github.com/hairglasses-studio/worktree-isolate): git worktrees for parallel agents
- [agentloop](https://github.com/hairglasses-studio/agentloop): guarded control loop with budget enforcement
- [agent-consensus](https://github.com/hairglasses-studio/agent-consensus): quorum before an agent acts
- [provider-quota](https://github.com/hairglasses-studio/provider-quota): LLM rate-limit headroom signal
- [provider-shim](https://github.com/hairglasses-studio/provider-shim): one interface over the Claude, Codex and Gemini CLIs
- [browserctl](https://github.com/hairglasses-studio/browserctl): Chrome DevTools Protocol reliability facade
- [syspressure](https://github.com/hairglasses-studio/syspressure): system pressure classifier

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report security issues as described in [SECURITY.md](SECURITY.md).

## License

MIT — see [LICENSE](LICENSE).
