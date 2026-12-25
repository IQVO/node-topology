package mcp_test

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Every tool call and resource read gets one span; refused and failed calls
// are errors; no span carries client-chosen text.
func TestToolCallsAreTraced(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	h, w := withWorld(t)
	ctx := context.Background()
	call(t, h.session, "get_node", map[string]any{"nodeId": w.dsNodeID})
	call(t, h.session, "get_node", map[string]any{"nodeId": "Zoe-missing"})
	_, _ = h.session.CallTool(ctx, &sdk.CallToolParams{Name: "Zoe-tool"})
	if _, err := h.session.ReadResource(ctx, &sdk.ReadResourceParams{URI: "warehouse://node-topology/service-areas/013"}); err != nil {
		t.Fatal(err)
	}

	want := []struct {
		name string
		code codes.Code
	}{
		{"mcp.tool get_node", codes.Unset},
		{"mcp.tool get_node", codes.Error},
		{"mcp.tool unknown", codes.Error},
		{"mcp.resource service_area", codes.Unset},
	}
	spans := recorder.Ended()
	if len(spans) != len(want) {
		t.Fatalf("spans = %d, want %d", len(spans), len(want))
	}
	for i, s := range spans {
		if s.Name() != want[i].name || s.Status().Code != want[i].code {
			t.Errorf("span %d = %q %v, want %q %v", i, s.Name(), s.Status().Code, want[i].name, want[i].code)
		}
		text := s.Status().Description
		for _, a := range s.Attributes() {
			text += a.Value.AsString()
		}
		if strings.Contains(text, "Zoe") || len(s.Events()) != 0 {
			t.Errorf("span %d carries client text or events: %q %v", i, text, s.Events())
		}
	}
}
