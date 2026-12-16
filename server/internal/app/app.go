// Package app composes the server: configuration, telemetry, the HTTP router and its lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/telemetry"
)

// DefaultShutdownTimeout is how long in-flight requests get to finish after the stop signal. With the
// telemetry flush that follows it stays under Docker's default 10 s between SIGTERM and SIGKILL
// (crmd's stopBudget).
const DefaultShutdownTimeout = 8 * time.Second

// ReadinessCheck reports whether a dependency is ready to serve; a non-nil error means not ready.
type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

// App is the composed server.
type App struct {
	cfg     *config.Config
	log     *slog.Logger
	tel     *telemetry.Telemetry
	router  chi.Router
	handler http.Handler
	checks  []ReadinessCheck

	// readiness is the last state /readyz saw, so it logs only changes (SPEC "Health").
	readiness readinessState

	// ShutdownTimeout bounds the graceful shutdown; DefaultShutdownTimeout unless changed before Serve.
	ShutdownTimeout time.Duration
}

// New composes the server. checks are the dependencies /readyz waits for.
func New(cfg *config.Config, logger *slog.Logger, tel *telemetry.Telemetry, checks ...ReadinessCheck) *App {
	a := &App{cfg: cfg, log: logger, tel: tel, checks: checks, ShutdownTimeout: DefaultShutdownTimeout}
	r := chi.NewRouter()
	r.Use(a.traceResponse, a.recoverer)
	r.NotFound(NotFound)
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "")
	})
	r.Get("/healthz", a.healthz)
	r.Get("/readyz", a.readyz)
	a.router = r
	a.handler = otelhttp.NewHandler(r, "http.server",
		otelhttp.WithTracerProvider(tel.TracerProvider),
		otelhttp.WithMeterProvider(tel.MeterProvider),
		otelhttp.WithPropagators(tel.Propagator),
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return r.Method }),
	)
	return a
}

// NotFound answers a request for which the server has nothing: 404 not_found as problem+json.
func NotFound(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteProblem(w, r, http.StatusNotFound, "not_found", "")
}

// MountWebUI serves the web app (webui.Handler) for every GET the server has no route for, so the
// app's own paths (/login, /members) load it. Paths under /v1 keep their problem answers: an API
// client never gets a page.
func (a *App) MountWebUI(web http.Handler) {
	a.router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/") {
			NotFound(w, r)
			return
		}
		web.ServeHTTP(w, r)
	})
}

// Handler is the server's HTTP handler, instrumented.
func (a *App) Handler() http.Handler { return a.handler }

// Run listens on the configured address and serves until ctx is canceled, then shuts down gracefully.
func (a *App) Run(ctx context.Context) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", a.cfg.HTTPAddr, err)
	}
	return a.Serve(ctx, ln)
}

// MaxHeaderBytes is the most a request's head (its request line, query string included, and its
// headers) may take: Go's default, named so the query tool's limit on its query string
// (analysis.QueryMaxEncoded) is checked to fit well within it.
const MaxHeaderBytes = http.DefaultMaxHeaderBytes

// Serve serves on ln until ctx is canceled, then stops accepting connections and waits up to
// ShutdownTimeout for in-flight requests. Requests are not canceled by ctx.
func (a *App) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           a.handler,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    MaxHeaderBytes,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelWarn),
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	a.log.InfoContext(ctx, "listening", "addr", ln.Addr().String())

	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	a.log.InfoContext(ctx, "shutting down", "timeout", a.ShutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	a.log.InfoContext(ctx, "stopped")
	return nil
}

func (*App) healthz(w http.ResponseWriter, _ *http.Request) {
	writeText(w, http.StatusOK, "ok")
}

func (a *App) readyz(w http.ResponseWriter, r *http.Request) {
	for _, c := range a.checks {
		if err := c.Check(r.Context()); err != nil {
			if a.readiness.set(c.Name) {
				// Not ready is a state the orchestrator acts on, not a failure of this request: a warning,
				// once per change, never one per probe (SPEC "Health").
				a.log.WarnContext(r.Context(), "not ready", "dependency", c.Name, "error", err.Error())
			}
			httpapi.WriteProblem(w, r, http.StatusServiceUnavailable, "not_ready", c.Name+" is not ready")
			return
		}
	}
	if a.readiness.set("") {
		a.log.InfoContext(r.Context(), "ready again")
	}
	writeText(w, http.StatusOK, "ok")
}

// readinessState is the dependency the last readiness probe found not ready, "" when all were ready.
// The server starts as ready, so the first ready probe logs nothing.
type readinessState struct {
	mu       sync.Mutex
	notReady string
}

// set records the dependency now not ready ("" for all ready) and reports whether that is a change.
// A different dependency failing counts as a change, so the warning names the one now down.
func (s *readinessState) set(notReady string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.notReady == notReady {
		return false
	}
	s.notReady = notReady
	return true
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write([]byte(body))
}

// traceResponse puts the request's trace context in the response (the Traceparent header) and names
// the span and its metrics after the matched route once routing is done.
func (a *App) traceResponse(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		a.tel.Propagator.Inject(ctx, propagation.HeaderCarrier(w.Header()))
		next.ServeHTTP(w, r)

		rctx := chi.RouteContext(ctx)
		if rctx == nil || rctx.RoutePattern() == "" {
			return
		}
		route := attribute.String("http.route", rctx.RoutePattern())
		span := trace.SpanFromContext(ctx)
		span.SetName(r.Method + " " + rctx.RoutePattern())
		span.SetAttributes(route)
		if labeler, ok := otelhttp.LabelerFromContext(ctx); ok {
			labeler.Add(route)
		}
	})
}

// recoverer turns a panic in a handler into one error log, an error span and a 500 problem response.
func (a *App) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				a.handlePanic(w, r, v)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (a *App) handlePanic(w http.ResponseWriter, r *http.Request, v any) {
	if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(v) // net/http's way to abort a response; it handles this one itself
	}
	ctx := r.Context()
	span := trace.SpanFromContext(ctx)
	span.SetStatus(codes.Error, "panic")
	span.AddEvent("panic", trace.WithAttributes(attribute.String("panic.value", fmt.Sprint(v))))
	a.log.ErrorContext(ctx, "panic while handling a request", "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
	httpapi.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
}
