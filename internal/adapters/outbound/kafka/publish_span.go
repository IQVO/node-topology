package kafka

import (
	"context"

	segmentio "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/node-topology/internal/application/outbox"
)

const tracerName = "github.com/claudioed/node-topology/internal/adapters/outbound/kafka"

// startPublishSpan opens the producer span of one outbox message, a child of
// the trace stored with the row, and returns the Kafka headers carrying the
// producer span's context. The stored message is not modified, and with no
// TracerProvider installed the headers are exactly the stored ones.
func startPublishSpan(ctx context.Context, m outbox.Message) ([]segmentio.Header, trace.Span) {
	carrier := propagation.MapCarrier{}
	for _, h := range m.Headers {
		carrier[h.Key] = h.Value
	}
	propagator := otel.GetTextMapPropagator()
	ctx, span := otel.Tracer(tracerName).Start(propagator.Extract(ctx, carrier), "publish "+m.Topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.operation.type", "send"),
			attribute.String("messaging.destination.name", m.Topic),
			attribute.String("messaging.message.id", m.EventID),
		))
	propagator.Inject(ctx, carrier)

	headers := make([]segmentio.Header, 0, len(m.Headers)+1)
	for _, h := range m.Headers {
		headers = append(headers, segmentio.Header{Key: h.Key, Value: []byte(carrier[h.Key])})
		delete(carrier, h.Key)
	}
	for _, key := range propagator.Fields() {
		if v, ok := carrier[key]; ok {
			headers = append(headers, segmentio.Header{Key: key, Value: []byte(v)})
		}
	}
	return headers, span
}
