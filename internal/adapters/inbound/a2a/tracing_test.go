package a2a_test

import (
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A client-chosen skill id never names a span, a request that is not a skill
// request still gets an errored span, and no status quotes the request.
func TestSkillSpansNeverCarryClientText(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	w := newWire(t, newHarness(t).readDeps())
	w.skill(t, "Zoe-jane@example.invalid", map[string]any{})
	w.skill(t, "", map[string]any{})
	w.skill(t, "find_nodes", map[string]any{"type": "Zoe-jane@example.invalid"})

	spans := recorder.Ended()
	if len(spans) != 3 {
		t.Fatalf("spans = %d, want 3", len(spans))
	}
	want := []struct{ name, status string }{
		{"a2a.skill unknown", "Unknown skill"},
		{"a2a.skill unknown", "Malformed skill request"},
		{"a2a.skill find_nodes", "Validation failed"},
	}
	for i, s := range spans {
		if s.Name() != want[i].name || s.Status().Code != codes.Error || s.Status().Description != want[i].status {
			t.Errorf("span %d = %q %v %q, want %q %q", i, s.Name(), s.Status().Code, s.Status().Description, want[i].name, want[i].status)
		}
		for _, a := range s.Attributes() {
			if a.Value.AsString() == "Zoe-jane@example.invalid" {
				t.Errorf("span %d attribute %s carries client text", i, a.Key)
			}
		}
	}
}
