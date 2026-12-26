package main

import (
	"bytes"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	inboundmcp "github.com/claudioed/node-topology/internal/adapters/inbound/mcp"
)

// A request the MCP SDK cannot decode must not be quoted in any log line, on
// slog or the standard logger.
func TestUndecodablePayloadsAreNotLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	previous := slog.Default()
	slog.SetDefault(logger)
	log.SetOutput(&buf)
	t.Cleanup(func() { slog.SetDefault(previous) })

	router := newRouter(inboundmcp.Handler(inboundmcp.NewServer(inboundmcp.Deps{})), logger, "test")
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_node","arguments":"Zoe-secret"}}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":"Zoe-secret"}`,
		`{"jsonrpc":"2.0","method":Zoe-secret`,
		`{"jsonrpc":"2.0","id":1,"method":"Zoe-secret"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		router.ServeHTTP(httptest.NewRecorder(), req)
	}
	if strings.Contains(buf.String(), "Zoe") {
		t.Fatalf("a payload reached the logs: %s", buf.String())
	}
}
