package flarelaravel

import (
	"context"
	"os"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestEntryPoints(t *testing.T) {
	args := os.Args
	os.Args = []string{"app", "migrate", "--force"}
	t.Cleanup(func() { os.Args = args })

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(entryPoints{}),
		sdktrace.WithSpanProcessor(recorder),
	)
	framework := provider.Tracer(frameworkModule)

	ctx, command := framework.Start(context.Background(), "migrate")
	_, query := framework.Start(ctx, "migrate", trace.WithSpanKind(trace.SpanKindClient))
	_, child := framework.Start(ctx, "migrate")
	_, job := framework.Start(context.Background(), "app/jobs.SendInvoice", trace.WithSpanKind(trace.SpanKindConsumer))
	_, task := framework.Start(context.Background(), "prune")
	_, own := provider.Tracer("app").Start(context.Background(), "migrate")
	for _, span := range []trace.Span{query, child, command, job, task, own} {
		span.End()
	}

	tests := []struct {
		name     string
		span     trace.Span
		wantType string
		wantKind string
	}{
		{"the command the process runs", command, "command", "cli"},
		{"a queued job", job, "job", "queue"},
		{"a client span named like the command", query, "", ""},
		{"a child span named like the command", child, "", ""},
		{"a scheduled task", task, "", ""},
		{"a span of the application", own, "", ""},
	}

	ended := map[trace.SpanID]map[attribute.Key]string{}
	for _, span := range recorder.Ended() {
		attrs := map[attribute.Key]string{}
		for _, kv := range span.Attributes() {
			attrs[kv.Key] = kv.Value.AsString()
		}
		ended[span.SpanContext().SpanID()] = attrs
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := ended[tt.span.SpanContext().SpanID()]
			if attrs["flare.span_type"] != tt.wantType || attrs["flare.entry_point.type"] != tt.wantKind {
				t.Errorf("got span type %q and entry point %q, want %q and %q",
					attrs["flare.span_type"], attrs["flare.entry_point.type"], tt.wantType, tt.wantKind)
			}
		})
	}
}
