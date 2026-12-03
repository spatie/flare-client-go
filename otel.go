package flare

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// scopeName is the OpenTelemetry instrumentation scope of this client.
const scopeName = "github.com/spatie/flare-client-go"

// TracerProvider returns an OpenTelemetry tracer provider that sends spans
// to Flare. The client flushes and shuts it down.
func (c *Client) TracerProvider() trace.TracerProvider {
	c.otelMu.Lock()
	defer c.otelMu.Unlock()

	if c.tracerProvider == nil {
		c.tracerProvider = c.newTracerProvider()
	}

	return c.tracerProvider
}

// LoggerProvider returns an OpenTelemetry logger provider that sends log
// records to Flare. The client flushes and shuts it down.
func (c *Client) LoggerProvider() log.LoggerProvider {
	c.otelMu.Lock()
	defer c.otelMu.Unlock()

	if c.loggerProvider == nil {
		c.loggerProvider = c.newLoggerProvider()
	}

	return c.loggerProvider
}

// LogHandler returns a [slog.Handler] that sends log records to Flare.
// Records logged with a context that carries a span are linked to its trace.
func (c *Client) LogHandler() slog.Handler {
	return minLevelHandler{
		Handler: otelslog.NewHandler(scopeName,
			otelslog.WithLoggerProvider(c.LoggerProvider()),
			otelslog.WithVersion(Version),
		),
		level: c.cfg.logLevel,
	}
}

func (c *Client) newTracerProvider() *sdktrace.TracerProvider {
	limits := sdktrace.NewSpanLimits()
	limits.AttributeValueLengthLimit = maxAttributeSize

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(c.otelResource()),
		sdktrace.WithRawSpanLimits(limits),
	}
	for _, processor := range c.cfg.spanProcessors {
		opts = append(opts, sdktrace.WithSpanProcessor(processor))
	}

	if !c.enabled() {
		opts = append(opts, sdktrace.WithSampler(sdktrace.NeverSample()))
	} else {
		opts = append(opts, sdktrace.WithSampler(c.sampler()))

		httpClient := *c.cfg.httpClient
		if httpClient.Transport == nil {
			httpClient.Transport = http.DefaultTransport
		}
		httpClient.Transport = lowercaseIDs{httpClient.Transport}

		exporter, err := otlptracehttp.New(context.Background(),
			otlptracehttp.WithEndpointURL(strings.TrimRight(c.cfg.endpoint, "/")+"/v1/traces"),
			otlptracehttp.WithEncoding(otlptracehttp.EncodingJSON),
			otlptracehttp.WithCompression(otlptracehttp.NoCompression),
			otlptracehttp.WithHTTPClient(&httpClient),
			otlptracehttp.WithHeaders(map[string]string{
				"x-api-token": c.cfg.key,
				"Accept":      "application/json",
				"User-Agent":  sdkName + "/" + Version,
			}),
		)
		if err != nil {
			c.cfg.onError(fmt.Errorf("flare: creating trace exporter: %w", err))
		} else {
			opts = append(opts, sdktrace.WithBatcher(spanExporter{exporter, c.cfg.onError}))
		}
	}

	return sdktrace.NewTracerProvider(opts...)
}

func (c *Client) newLoggerProvider() *sdklog.LoggerProvider {
	opts := []sdklog.LoggerProviderOption{sdklog.WithResource(c.otelResource())}
	if c.enabled() {
		opts = append(opts, sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter{c})))
	}

	return sdklog.NewLoggerProvider(opts...)
}

// sampler samples traces that start here by trace ID. A trace that starts
// in another process is sampled at random unless that process is trusted:
// its sampled flag and its trace ID both come from the request.
func (c *Client) sampler() sdktrace.Sampler {
	root := sdktrace.TraceIDRatioBased(c.cfg.sampleRate)
	if c.cfg.trustRemote {
		return sdktrace.ParentBased(root)
	}

	remote := randomSampler{c.cfg.sampleRate}

	return sdktrace.ParentBased(root,
		sdktrace.WithRemoteParentSampled(remote),
		sdktrace.WithRemoteParentNotSampled(remote),
	)
}

// randomSampler samples a share of spans without looking at the trace ID.
type randomSampler struct {
	rate float64
}

func (s randomSampler) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	decision := sdktrace.Drop
	if rand.Float64() < s.rate { //nolint:gosec // sampling needs no secure randomness
		decision = sdktrace.RecordAndSample
	}

	return sdktrace.SamplingResult{
		Decision:   decision,
		Tracestate: trace.SpanContextFromContext(p.ParentContext).TraceState(),
	}
}

func (randomSampler) Description() string { return "flare.randomSampler" }

func (c *Client) otelResource() *resource.Resource {
	attrs := make([]attribute.KeyValue, 0, len(c.resource))
	for key, value := range c.resource {
		switch value := value.(type) {
		case string:
			attrs = append(attrs, attribute.String(key, value))
		case int:
			attrs = append(attrs, attribute.Int(key, value))
		case bool:
			attrs = append(attrs, attribute.Bool(key, value))
		}
	}

	return resource.NewSchemaless(attrs...)
}

func (c *Client) flushOTel(ctx context.Context) error {
	tracers, loggers := c.providers()

	var errs []error
	if tracers != nil {
		errs = append(errs, tracers.ForceFlush(ctx))
	}
	if loggers != nil {
		errs = append(errs, loggers.ForceFlush(ctx))
	}

	return errors.Join(errs...)
}

func (c *Client) shutdownOTel(ctx context.Context) error {
	tracers, loggers := c.providers()

	var errs []error
	if tracers != nil {
		errs = append(errs, tracers.Shutdown(ctx))
	}
	if loggers != nil {
		errs = append(errs, loggers.Shutdown(ctx))
	}

	return errors.Join(errs...)
}

func (c *Client) providers() (*sdktrace.TracerProvider, *sdklog.LoggerProvider) {
	c.otelMu.Lock()
	defer c.otelMu.Unlock()

	return c.tracerProvider, c.loggerProvider
}

// recordOnSpan adds the error to the span in ctx. Flare links the two
// through exception.id, which matches the tracking UUID of the report.
func recordOnSpan(ctx context.Context, o *occurrence) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}

	span.AddEvent("exception", trace.WithTimestamp(o.seenAt), trace.WithAttributes(
		attribute.String("flare.span_event_type", "exception"),
		attribute.String("exception.id", o.trackingUUID),
		attribute.String("exception.type", o.class),
		attribute.String("exception.message", o.message),
		attribute.Bool("exception.handled", !o.panicked),
	))
	if o.panicked {
		span.SetStatus(codes.Error, o.message)
	}
}

// spanExporter passes failed exports to the client's error handler instead
// of OpenTelemetry's global one.
type spanExporter struct {
	sdktrace.SpanExporter

	onError func(error)
}

func (e spanExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if err := e.SpanExporter.ExportSpans(ctx, spans); err != nil {
		e.onError(fmt.Errorf("flare: sending traces: %w", err))
	}

	return nil
}

// minLevelHandler drops records below level.
type minLevelHandler struct {
	slog.Handler

	level slog.Leveler
}

func (h minLevelHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= h.level.Level() && h.Handler.Enabled(ctx, level)
}

func (h minLevelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return minLevelHandler{h.Handler.WithAttrs(attrs), h.level}
}

func (h minLevelHandler) WithGroup(name string) slog.Handler {
	return minLevelHandler{h.Handler.WithGroup(name), h.level}
}
