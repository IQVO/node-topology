package httpobs

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestUseObservabilityExcludesProbesAndRecovers(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	previousTP, previousMP := otel.GetTracerProvider(), otel.GetMeterProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetTracerProvider(previousTP); otel.SetMeterProvider(previousMP) })

	var logs bytes.Buffer
	r := chi.NewRouter()
	UseObservability(r, "svc", slog.New(slog.NewJSONHandler(&logs, nil)), nil)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	r.Get("/healthz", ok)
	r.Get("/readyz", ok)
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("secret-payload") })
	get := func(path string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}

	get("/healthz")
	get("/readyz")
	if len(rec.Ended()) != 0 || logs.Len() != 0 || durations(t, reader) != 0 {
		t.Fatalf("probes left telemetry: spans=%d logs=%s", len(rec.Ended()), logs.String())
	}
	if code := get("/boom"); code != http.StatusInternalServerError {
		t.Fatalf("panic answered %d, want 500", code)
	}
	if len(rec.Ended()) != 1 || durations(t, reader) != 1 {
		t.Fatalf("spans=%d durations=%d, want 1 and 1", len(rec.Ended()), durations(t, reader))
	}
	got := logs.String()
	if !strings.Contains(got, `"panic_type":"string"`) || strings.Contains(got, "secret-payload") {
		t.Fatalf("panic log = %s", got)
	}
}

func durations(t *testing.T, reader sdkmetric.Reader) (n uint64) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == "http.server.request.duration" {
				for _, p := range h.DataPoints {
					n += p.Count
				}
			}
		}
	}
	return n
}
