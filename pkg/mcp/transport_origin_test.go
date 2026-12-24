package mcp

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/giantswarm/mcp-toolkit/httpx"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Both HTTP transports refuse a browser request from a foreign origin and
// admit a request without an Origin.
func TestHTTPTransportsValidateOrigin(t *testing.T) {
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`
	for name, tc := range map[string]struct {
		run                func(ctx context.Context, addr string) error
		method, path, body string
		allowed            int
	}{
		"streamable HTTP": {func(ctx context.Context, addr string) error {
			return RunStreamableHTTPServer(mcpserver.NewMCPServer("test", "0"), addr, "/mcp", ctx, nil, httpx.OriginPolicy{})
		}, http.MethodPost, "/mcp", initialize, http.StatusOK},
		"SSE stream": {func(ctx context.Context, addr string) error {
			return RunSSEServer(mcpserver.NewMCPServer("test", "0"), addr, "/sse", "/message", ctx, nil, httpx.OriginPolicy{})
		}, http.MethodGet, "/sse", "", http.StatusOK},
		"SSE message": {func(ctx context.Context, addr string) error {
			return RunSSEServer(mcpserver.NewMCPServer("test", "0"), addr, "/sse", "/message", ctx, nil, httpx.OriginPolicy{})
		}, http.MethodPost, "/message", initialize, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			addr := ln.Addr().String()
			require.NoError(t, ln.Close())

			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- tc.run(ctx, addr) }()
			defer func() {
				cancel()
				assert.NoError(t, <-done)
			}()
			require.Eventually(t, func() bool {
				conn, err := net.Dial("tcp", addr)
				if err != nil {
					return false
				}
				return conn.Close() == nil
			}, 5*time.Second, 20*time.Millisecond)

			status := func(origin string) int {
				reqCtx, stop := context.WithCancel(ctx)
				defer stop()
				req, err := http.NewRequestWithContext(reqCtx, tc.method, "http://"+addr+tc.path, strings.NewReader(tc.body))
				require.NoError(t, err)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				resp, err := http.DefaultClient.Do(req)
				require.NoError(t, err)
				require.NoError(t, resp.Body.Close())
				return resp.StatusCode
			}
			assert.Equal(t, tc.allowed, status(""))
			assert.Equal(t, http.StatusForbidden, status("https://evil.example"))
		})
	}
}
