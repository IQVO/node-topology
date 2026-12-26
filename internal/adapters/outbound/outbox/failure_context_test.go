package outbox

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/node-topology/internal/application/outbox"
)

func TestFailureContextCarriesTheRowsTrace(t *testing.T) {
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })

	err := &outbox.SendFailureError{Err: errors.New("x"), Message: outbox.Message{Headers: []outbox.Header{
		{Key: "traceparent", Value: "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"},
	}}}
	got := trace.SpanContextFromContext(failureContext(context.Background(), err)).TraceID().String()
	if got != "0af7651916cd43dd8448eb211c80319c" {
		t.Fatalf("trace id = %s", got)
	}
	if trace.SpanContextFromContext(failureContext(context.Background(), errors.New("x"))).IsValid() {
		t.Fatal("an error without a row must leave the context alone")
	}
}
