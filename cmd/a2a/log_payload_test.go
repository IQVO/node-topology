package main

import (
	"bytes"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	inbounda2a "github.com/claudioed/node-topology/internal/adapters/inbound/a2a"
)

// A request the A2A SDK cannot decode must not be quoted in any log line, on
// slog or the standard logger.
func TestUndecodablePayloadsAreNotLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	previous := slog.Default()
	slog.SetDefault(logger)
	log.SetOutput(&buf)
	t.Cleanup(func() { slog.SetDefault(previous) })

	router := newRouter(inbounda2a.Handler(inbounda2a.NewExecutor(inbounda2a.Deps{})),
		inbounda2a.Card(inbounda2a.Config{AgentURL: "http://a2a.invalid/", Version: "test"}), logger, "test")
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"SendMessage","params":{"message":"Zoe-secret"}}`,
		`{"jsonrpc":"2.0","id":1,"method":"message/send","params":{"message":{"parts":"Zoe-secret"}}}`,
		`{"jsonrpc":"2.0","method":Zoe-secret`,
		`{"jsonrpc":"2.0","id":1,"method":"Zoe-secret"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/a2a", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(httptest.NewRecorder(), req)
	}
	if strings.Contains(buf.String(), "Zoe") {
		t.Fatalf("a payload reached the logs: %s", buf.String())
	}
}
