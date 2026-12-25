package kafka

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/node-topology/internal/application/outbox"
)

// Each published message gets a producer span parented to the trace stored
// with the row, and its traceparent header names that span.
func TestRelaySinkOpensOneProducerSpanPerMessage(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	// Restoring the global delegator would keep it delegating to this test's
	// provider, so install no-ops for the tests that follow.
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	const stored = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	msg := outbox.Message{EventID: "e1", Topic: "a.events", Headers: []outbox.Header{
		{Key: "content-type", Value: "x"}, {Key: "traceparent", Value: stored},
	}}
	fw := &fakeWriter{}
	if err := NewRelaySinkWithWriter(fw).Send(context.Background(), msg, msg); err != nil {
		t.Fatal(err)
	}
	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	for i, s := range spans {
		sc := s.SpanContext()
		if s.SpanKind() != trace.SpanKindProducer || s.Name() != "publish a.events" ||
			s.Parent().SpanID().String() != "b7ad6b7169203331" || sc.TraceID().String() != "0af7651916cd43dd8448eb211c80319c" {
			t.Errorf("span %d = %q %v parent %s", i, s.Name(), s.SpanKind(), s.Parent().SpanID())
		}
	}
	for i, m := range fw.got {
		if len(m.Headers) != 2 || string(m.Headers[1].Value) == stored {
			t.Errorf("message %d headers = %v, want content-type and the producer's traceparent", i, m.Headers)
		}
	}
	if msg.Headers[1].Value != stored {
		t.Errorf("the stored message was modified: %v", msg.Headers)
	}

	fw.err = errors.New("broker down")
	_ = NewRelaySinkWithWriter(fw).Send(context.Background(), msg)
	if got := recorder.Ended()[2].Status().Code; got != codes.Error {
		t.Errorf("failed publish status = %v, want Error", got)
	}
}
