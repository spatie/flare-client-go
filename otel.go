package flare

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"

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
// Flare shows the package that logged a record as its target.
func (c *Client) LogHandler() slog.Handler {
	return logHandler{
		provider: c.LoggerProvider(),
		level:    c.cfg.logLevel,
		byCaller: &sync.Map{},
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

// linkToTrace gives the report the trace and span of ctx. The tracer also
// creates IDs for traces it drops, and a span can come from another tracer
// provider, so the trace only counts as sampled when this client exports it.
func (c *Client) linkToTrace(ctx context.Context, o *occurrence) {
	span := trace.SpanFromContext(ctx)
	sc := span.SpanContext()
	if !sc.IsValid() {
		return
	}

	tracers, _ := c.providers()

	o.traceID = sc.TraceID().String()
	o.spanID = sc.SpanID().String()
	o.traceSampled = sc.IsSampled() && span.TracerProvider() == tracers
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

// logHandler drops records below level and sends the rest under the
// package that logged them. OpenTelemetry calls that name the scope.
type logHandler struct {
	provider log.LoggerProvider
	level    slog.Leveler
	// steps are the WithAttrs and WithGroup calls so far. Each package gets
	// its own handler, and they are replayed on it.
	steps []func(slog.Handler) slog.Handler
	// byCaller holds the handler for each place that logs, by program counter.
	byCaller *sync.Map
}

func (h logHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	if cached, ok := h.byCaller.Load(record.PC); ok {
		return cached.(slog.Handler).Handle(ctx, record) //nolint:forcetypeassert // only handlers are stored
	}

	var handler slog.Handler = otelslog.NewHandler(packageOf(record.PC), otelslog.WithLoggerProvider(h.provider))
	for _, step := range h.steps {
		handler = step(handler)
	}
	h.byCaller.Store(record.PC, handler)

	return handler.Handle(ctx, record)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return h.with(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}

func (h logHandler) with(step func(slog.Handler) slog.Handler) slog.Handler {
	h.steps = append(slices.Clip(h.steps), step)
	h.byCaller = &sync.Map{}

	return h
}

// packageOf returns the package of the function at pc, such as
// "app/handlers". It returns the name of this client when pc is unknown.
func packageOf(pc uintptr) string {
	if pc != 0 {
		frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
		if pkg, _ := splitFunction(unescape(frame.Function)); pkg != "" {
			return pkg
		}
	}

	return scopeName
}
