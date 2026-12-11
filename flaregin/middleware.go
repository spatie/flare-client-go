// Package flaregin provides Gin middleware that reports panics and traces
// requests with Flare.
package flaregin

import (
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	flare "github.com/spatie/flare-client-go"
)

const (
	scopeName    = "github.com/spatie/flare-client-go/flaregin"
	maxValueSize = 2048
)

// Middleware returns middleware that traces each request and reports
// panics to Flare. A panic is passed on after it is reported, so add the
// middleware after gin.Recovery:
//
//	router := gin.Default()
//	router.Use(flaregin.Middleware(client))
//
// Errors reported inside a handler with the request's context are linked to
// the request and its trace:
//
//	client.Report(c.Request.Context(), err)
func Middleware(client *flare.Client) gin.HandlerFunc {
	tracer := client.TracerProvider().Tracer(scopeName, trace.WithInstrumentationVersion(flare.Version))
	propagator := propagation.TraceContext{}

	return func(c *gin.Context) {
		r := c.Request
		attrs := requestAttributes(client, r, c.FullPath())

		ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx = flare.ContextWithAttributes(ctx, attrs)
		ctx, span := tracer.Start(ctx, spanName(r.Method, c.FullPath()), trace.WithSpanKind(trace.SpanKindServer))
		c.Request = r.WithContext(ctx)

		defer func() {
			recovered := recover()
			status := c.Writer.Status()
			if recovered != nil && recovered != http.ErrAbortHandler { //nolint:errorlint // a panic value is compared, not an error chain
				client.ReportPanic(ctx, recovered)
				status = http.StatusInternalServerError
			}

			finishSpan(span, attrs, status)

			if recovered != nil {
				panic(recovered)
			}
		}()

		c.Next()
	}
}

func spanName(method, route string) string {
	if route == "" {
		return method
	}

	return method + " " + route
}

func finishSpan(span trace.Span, requestAttrs map[string]any, status int) {
	if !span.IsRecording() {
		span.End()

		return
	}

	attrs := []attribute.KeyValue{
		attribute.String("flare.span_type", "request"),
		attribute.Int("http.response.status_code", status),
	}
	for key, value := range requestAttrs {
		attrs = append(attrs, attribute.String(key, value.(string)))
	}
	span.SetAttributes(attrs...)

	if status >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, http.StatusText(status))
	}
	span.End()
}

// requestAttributes describes the request for both spans and error reports.
// Every value is a string. The route is empty when no route matched.
func requestAttributes(client *flare.Client, r *http.Request, route string) map[string]any {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	url := truncate(client.RedactURL(scheme + "://" + r.Host + r.URL.RequestURI()))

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
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && !client.CensorsClientIPs() {
		attrs["client.address"] = host
	}
	if route != "" {
		attrs["http.route"] = route
		attrs["flare.entry_point.handler.identifier"] = r.Method + " " + route
	}

	return attrs
}

// truncate keeps a value from the request at a sane size.
func truncate(s string) string {
	if len(s) <= maxValueSize {
		return s
	}

	return strings.ToValidUTF8(s[:maxValueSize], "") + "…"
}
