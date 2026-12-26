package outbox

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/claudioed/node-topology/internal/application/outbox"
)

// failureContext returns ctx carrying the trace stored with the row that
// failed, so the failure's log line has that trace_id.
func failureContext(ctx context.Context, err error) context.Context {
	var sf *outbox.SendFailureError
	if !errors.As(err, &sf) {
		return ctx
	}
	carrier := propagation.MapCarrier{}
	for _, h := range sf.Message.Headers {
		carrier[h.Key] = h.Value
	}
	return otel.GetTextMapPropagator().Extract(ctx, carrier)
}
