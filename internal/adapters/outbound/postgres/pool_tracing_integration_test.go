//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/claudioed/node-topology/internal/adapters/outbound/postgres"
	"github.com/claudioed/node-topology/internal/testing/pgtest"
)

// A query under a span is a child span that holds the statement, never the
// argument values; a query without a span (the relay's polling) records none.
func TestPoolTracesQueriesWithoutArgumentValues(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	pool, err := postgres.NewPool(context.Background(), pgtest.URL(t))
	noErr(t, err)
	t.Cleanup(pool.Close)

	_, err = pool.Exec(context.Background(), `SELECT $1::text`, "unspanned")
	noErr(t, err)
	if got := len(pgxSpans(recorder)); got != 0 {
		t.Fatalf("a query without a parent recorded %d spans", got)
	}

	ctx, parent := provider.Tracer("test").Start(context.Background(), "parent")
	_, err = pool.Exec(ctx, `SELECT $1::text`, "secret-value")
	noErr(t, err)
	parent.End()

	found := false
	for _, s := range pgxSpans(recorder) {
		text := s.Name()
		for _, a := range s.Attributes() {
			text += " " + a.Value.Emit()
		}
		if strings.Contains(text, "secret-value") {
			t.Fatalf("span carries an argument value: %s", text)
		}
		found = found || (strings.Contains(text, "SELECT $1::text") && s.Parent().SpanID() == parent.SpanContext().SpanID())
	}
	if !found {
		t.Fatal("no child span holds the statement")
	}
}

// pgxSpans drops the spans testcontainers' Docker client records.
func pgxSpans(r *tracetest.SpanRecorder) (out []sdktrace.ReadOnlySpan) {
	for _, s := range r.Ended() {
		if strings.Contains(s.InstrumentationScope().Name, "otelpgx") {
			out = append(out, s)
		}
	}
	return out
}
