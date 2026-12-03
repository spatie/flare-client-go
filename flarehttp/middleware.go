// Package flarehttp provides net/http middleware that reports panics and
// traces requests with Flare.
package flarehttp

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/internal/scope"
)

const (
	scopeName    = "github.com/spatie/flare-client-go/flarehttp"
	maxValueSize = 2048
)

// Middleware returns middleware that traces each request and reports
// panics to Flare. A panic is passed on after it is reported, so the server
// handles it as it would without the middleware.
//
// Errors reported inside a handler with the request's context are linked to
// the request and its trace:
//
//	client.Report(r.Context(), err)
func Middleware(client *flare.Client) func(http.Handler) http.Handler {
	tracer := client.TracerProvider().Tracer(scopeName, trace.WithInstrumentationVersion(flare.Version))
	propagator := propagation.TraceContext{}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))

			// The router below sets r.Pattern, so the attributes are read
			// when an error is reported, not now.
			ctx = scope.With(ctx, func() map[string]any { return requestAttributes(r, client.CensorsClientIPs()) })

			ctx, span := tracer.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer))
			r = r.WithContext(ctx)
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

			defer func() {
				recovered := recover()
				if recovered != nil && recovered != http.ErrAbortHandler { //nolint:errorlint // a panic value is compared, not an error chain
					client.ReportPanic(ctx, recovered)
					sw.status = http.StatusInternalServerError
				}

				finishSpan(span, r, sw.status, client.CensorsClientIPs())

				if recovered != nil {
					panic(recovered)
				}
			}()

			next.ServeHTTP(sw, r)
		})
	}
}

func finishSpan(span trace.Span, r *http.Request, status int, censorIPs bool) {
	if !span.IsRecording() {
		span.End()

		return
	}

	attrs := []attribute.KeyValue{
		attribute.String("flare.span_type", "request"),
		attribute.Int("http.response.status_code", status),
	}
	for key, value := range requestAttributes(r, censorIPs) {
		attrs = append(attrs, attribute.String(key, value.(string)))
	}
	span.SetAttributes(attrs...)

	if route := route(r); route != "" {
		span.SetName(r.Method + " " + route)
	}
	if status >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, http.StatusText(status))
	}
	span.End()
}

// requestAttributes describes the request for both spans and error reports.
// Every value is a string.
func requestAttributes(r *http.Request, censorIPs bool) map[string]any {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	url := truncate(flare.RedactURL(scheme + "://" + r.Host + r.URL.RequestURI()))

	attrs := map[string]any{
		"flare.entry_point.type":  "web",
		"flare.entry_point.value": url,
		"http.request.method":     r.Method,
		"url.full":                url,
		"url.scheme":              scheme,
		"url.path":                truncate(r.URL.Path),
		"server.address":          truncate(r.Host),
	}
	if agent := r.UserAgent(); agent != "" {
		attrs["user_agent.original"] = truncate(agent)
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && !censorIPs {
		attrs["client.address"] = host
	}
	if route := route(r); route != "" {
		attrs["http.route"] = route
		attrs["flare.entry_point.handler.identifier"] = r.Method + " " + route
	}

	return attrs
}

// route returns the path of the pattern that matched the request, such as
// "/users/{id}". It is empty when no http.ServeMux pattern matched.
func route(r *http.Request) string {
	// A pattern can start with a method: "GET /users/{id}".
	if _, path, found := strings.Cut(r.Pattern, " "); found {
		return strings.TrimSpace(path)
	}

	return r.Pattern
}

// truncate keeps a value from the request at a sane size.
func truncate(s string) string {
	if len(s) <= maxValueSize {
		return s
	}

	return strings.ToValidUTF8(s[:maxValueSize], "") + "…"
}

// statusWriter records the status code of the response.
type statusWriter struct {
	http.ResponseWriter

	status int
	wrote  bool
}

// WriteHeader records the first final status. Informational ones, such as
// 103, come before it.
func (w *statusWriter) WriteHeader(status int) {
	if !w.wrote && (status >= http.StatusOK || status == http.StatusSwitchingProtocols) {
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true

	return w.ResponseWriter.Write(b)
}

// ReadFrom keeps the fast path for file responses.
func (w *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	w.wrote = true

	return io.Copy(w.ResponseWriter, r)
}

// Hijack keeps WebSocket upgrades working.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *statusWriter) Push(target string, opts *http.PushOptions) error {
	if pusher, ok := w.ResponseWriter.(http.Pusher); ok {
		return pusher.Push(target, opts)
	}

	return http.ErrNotSupported
}

// Flush keeps streaming handlers working.
func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the original writer.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
