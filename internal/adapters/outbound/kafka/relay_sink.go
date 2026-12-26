package kafka

import (
	"context"
	"fmt"

	segmentio "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/node-topology/internal/application/outbox"
)

// Writer is the subset of *segmentio.Writer RelaySink depends on, so unit
// tests can substitute a fake.
type Writer interface {
	WriteMessages(ctx context.Context, msgs ...segmentio.Message) error
}

// RelaySink writes already-encoded outbox messages to the topic each names.
// Its Writer has NO fixed Topic (kafka-go requires exactly one of
// Writer.Topic / Message.Topic); NewWriter configures RequireAll acks, the
// Hash balancer on the key and AllowAutoTopicCreation. Constructing it never
// dials.
type RelaySink struct {
	writer Writer
}

// NewRelaySink constructs a RelaySink over brokers (comma separated). It does
// not dial.
func NewRelaySink(brokers string) *RelaySink { return NewRelaySinkWithWriter(NewWriter(brokers)) }

// NewRelaySinkWithWriter constructs a RelaySink over an explicit Writer (a
// fake in tests). The writer must NOT have a Topic set.
func NewRelaySinkWithWriter(w Writer) *RelaySink { return &RelaySink{writer: w} }

// Send writes msgs in one WriteMessages call.
func (s *RelaySink) Send(ctx context.Context, msgs ...outbox.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	out := make([]segmentio.Message, len(msgs))
	spans := make([]trace.Span, 0, len(msgs))
	defer func() {
		for _, span := range spans {
			span.End()
		}
	}()
	for i, m := range msgs {
		if m.Topic == "" {
			return fmt.Errorf("kafka relay sink: message %d (%s) has no topic", i, m.EventType)
		}
		headers, span := startPublishSpan(ctx, m)
		spans = append(spans, span)
		out[i] = segmentio.Message{Topic: m.Topic, Key: m.Key, Value: m.Value, Headers: headers}
	}
	if err := s.writer.WriteMessages(ctx, out...); err != nil {
		for _, span := range spans {
			span.RecordError(err)
			span.SetStatus(codes.Error, "publish failed")
		}
		return fmt.Errorf("kafka relay sink: write %d message(s): %w", len(out), err)
	}
	return nil
}

// Close releases the underlying Kafka writer.
func (s *RelaySink) Close() error {
	if w, ok := s.writer.(*segmentio.Writer); ok {
		return w.Close()
	}
	return nil
}
