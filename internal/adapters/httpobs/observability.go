package httpobs

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"
)

// UseObservability installs the fleet's standard HTTP chain on r, in this
// order: RequestID, otelchi server span (named after the route pattern),
// request duration histogram, request log, panic recovery. The probe paths are
// kept out of spans, metrics and logs. recoverer nil means Recoverer(logger).
// Call it before registering routes, and after telemetry.Setup (otelchimetric
// binds the global MeterProvider here).
func UseObservability(r chi.Router, serviceName string, logger *slog.Logger, recoverer func(http.Handler) http.Handler) {
	if recoverer == nil {
		recoverer = Recoverer(logger)
	}
	duration := otelchimetric.NewServerRequestDuration(otelchimetric.NewBaseConfig(serviceName))
	r.Use(
		middleware.RequestID,
		otelchi.Middleware(serviceName, otelchi.WithChiRoutes(r),
			otelchi.WithFilter(func(r *http.Request) bool { return !quietPaths[r.URL.Path] })),
		skipProbes(duration),
		RequestLogger(logger),
		recoverer,
	)
}

// skipProbes applies mw to every request except the probe paths.
func skipProbes(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		wrapped := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if quietPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			wrapped.ServeHTTP(w, r)
		})
	}
}

// Recoverer turns a panic into a 500 and logs it inside the request's span.
// Only the panic's type is logged: its value may quote the request payload.
func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				p := recover()
				if p == nil {
					return
				}
				if p == http.ErrAbortHandler { //nolint:errorlint // the sentinel is compared by identity on purpose
					panic(p)
				}
				logger.ErrorContext(r.Context(), "panic in handler", "panic_type", fmt.Sprintf("%T", p), "route", routePattern(r))
				w.WriteHeader(http.StatusInternalServerError)
			}()
			next.ServeHTTP(w, r)
		})
	}
}
