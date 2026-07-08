// Command basic demonstrates mcp-gateway's composable middleware chain in
// front of two kinds of backends:
//
//   - a namespace-routed JSON-RPC backend ("session"), reached via the
//     gateway's method-based routing (RegisterBackend + the "namespace.tool"
//     convention);
//   - a real github.com/mark3labs/mcp-go MCP server ("echo"), mounted
//     directly on the gateway's local mux so that it still passes through
//     the audit -> auth -> rate-limit chain.
//
// Run it with:
//
//	go run ./examples/basic
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"time"

	gateway "github.com/hairglasses-studio/mcp-gateway"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const apiKey = "demo-api-key"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// --- Backend 1: a plain JSON-RPC service registered under the
	// "session" namespace. The gateway forwards any JSON-RPC request whose
	// method starts with "session." (or "session/") to it untouched.
	sessionBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","result":{"echoed":%s},"id":1}`, body)
	}))
	defer sessionBackend.Close()
	sessionURL, err := url.Parse(sessionBackend.URL)
	if err != nil {
		return fmt.Errorf("parse session backend url: %w", err)
	}

	// --- Backend 2: a real mcp-go MCP server exposing one tool ("echo"),
	// served over streamable-HTTP and mounted directly on the gateway's mux.
	mcpServer := server.NewMCPServer("echo-backend", "1.0.0",
		server.WithToolCapabilities(false),
	)
	mcpServer.AddTool(
		mcp.NewTool("echo",
			mcp.WithDescription("Echoes the provided message back to the caller."),
			mcp.WithString("message", mcp.Required(), mcp.Description("Text to echo back.")),
		),
		func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			msg := req.GetString("message", "")
			return mcp.NewToolResultText("echo: " + msg), nil
		},
	)
	streamableServer := server.NewStreamableHTTPServer(mcpServer)

	// --- Compose the gateway: audit -> auth -> rate-limit -> route.
	var auditLog bytes.Buffer
	auth := gateway.NewAuth(nil)
	auth.AddKey(apiKey)

	gw := gateway.NewGateway(
		gateway.WithAudit(gateway.NewAuditLogger(io.MultiWriter(os.Stdout, &auditLog))),
		gateway.WithAuth(auth),
		gateway.WithRateLimiter(gateway.NewRateLimiter(5, 5)),
	)
	gw.RegisterBackend("session", sessionURL)
	gw.Handle("/mcp", streamableServer)

	gwServer := httptest.NewServer(gw)
	defer gwServer.Close()

	fmt.Println("--- 1. namespace-routed JSON-RPC call (session.list) ---")
	if err := callSessionList(gwServer.URL); err != nil {
		return err
	}

	fmt.Println("\n--- 2. real MCP tools/call against the locally-mounted mcp-go server ---")
	if err := callEchoTool(gwServer.URL + "/mcp"); err != nil {
		return err
	}

	fmt.Println("\n--- 3. missing/invalid API key is rejected by the auth middleware ---")
	if err := callWithoutAuth(gwServer.URL); err != nil {
		return err
	}

	return nil
}

func callSessionList(baseURL string) error {
	payload := `{"jsonrpc":"2.0","method":"session.list","params":{},"id":1}`
	req, err := http.NewRequest(http.MethodPost, baseURL, bytes.NewReader([]byte(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("status=%d body=%s\n", resp.StatusCode, body)
	return nil
}

func callEchoTool(mcpURL string) error {
	c, err := client.NewStreamableHttpClient(mcpURL,
		transport.WithHTTPHeaders(map[string]string{"X-API-Key": apiKey}),
	)
	if err != nil {
		return fmt.Errorf("new mcp client: %w", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := c.Start(ctx); err != nil {
		return fmt.Errorf("start mcp client: %w", err)
	}

	if _, err := c.Initialize(ctx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo:      mcp.Implementation{Name: "mcp-gateway-example", Version: "1.0.0"},
		},
	}); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}

	result, err := c.CallTool(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "echo",
			Arguments: map[string]any{"message": "hello through the gateway"},
		},
	})
	if err != nil {
		return fmt.Errorf("call tool: %w", err)
	}

	out, _ := json.Marshal(result)
	fmt.Printf("result=%s\n", out)
	return nil
}

func callWithoutAuth(baseURL string) error {
	payload := `{"jsonrpc":"2.0","method":"session.list","params":{},"id":2}`
	req, err := http.NewRequest(http.MethodPost, baseURL, bytes.NewReader([]byte(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// Deliberately no X-API-Key header.

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("status=%d body=%s\n", resp.StatusCode, body)
	return nil
}
