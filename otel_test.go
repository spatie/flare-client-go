package flare

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// drain returns every request received so far.
func drain(requests <-chan received) []received {
	var all []received
	for {
		select {
		case r := <-requests:
			all = append(all, r)
		default:
			return all
		}
	}
}

// find returns the body of the first request for path.
func find(t *testing.T, requests []received, path string) map[string]any {
	t.Helper()

	for _, r := range requests {
		if r.path != path {
			continue
		}
		if r.header.Get("x-api-token") != "test-key" {
			t.Errorf("%s: x-api-token = %q", path, r.header.Get("x-api-token"))
		}
		if r.header.Get("Content-Type") != "application/json" {
			t.Errorf("%s: Content-Type = %q", path, r.header.Get("Content-Type"))
		}

		return r.body
	}
	t.Fatalf("nothing was sent to %s", path)

	return nil
}

// dig walks nested JSON objects and arrays by key or index.
func dig(t *testing.T, value any, path ...any) any {
	t.Helper()

	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("dig %v: %q is not in an object", path, step)
			}
			value = object[step]
		case int:
			array, ok := value.([]any)
			if !ok || step >= len(array) {
				t.Fatalf("dig %v: index %d is out of range", path, step)
			}
			value = array[step]
		}
	}

	return value
}

// attributes turns an OTLP attribute list into a map of its typed values.
func attributes(t *testing.T, list any) map[string]any {
	t.Helper()

	out := map[string]any{}
	items, _ := list.([]any)
	for _, item := range items {
		for _, value := range dig(t, item, "value").(map[string]any) {
			out[dig(t, item, "key").(string)] = value
		}
	}

	return out
}

func TestClient_TracerProvider(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithServiceName("shop"), WithTraceSampleRate(1))

	ctx, span := client.TracerProvider().Tracer("test").Start(context.Background(), "GET /users")
	client.Report(ctx, errors.New("boom"))
	span.End()
	flush(t, client)

	sentRequests := drain(requests)
	traces := find(t, sentRequests, "/v1/traces")

	resource := attributes(t, dig(t, traces, "resourceSpans", 0, "resource", "attributes"))
	if resource["service.name"] != "shop" || resource["telemetry.sdk.name"] != "spatie/flare-client-go" {
		t.Errorf("resource attributes = %v", resource)
	}

	sent := dig(t, traces, "resourceSpans", 0, "scopeSpans", 0, "spans", 0)
	if dig(t, sent, "name") != "GET /users" {
		t.Errorf("span name = %v", dig(t, sent, "name"))
	}
	if id := dig(t, sent, "traceId"); id != span.SpanContext().TraceID().String() {
		t.Errorf("traceId = %v, want lowercase hex %s", id, span.SpanContext().TraceID())
	}

	event := dig(t, sent, "events", 0)
	if dig(t, event, "name") != "exception" {
		t.Errorf("event name = %v, want exception", dig(t, event, "name"))
	}
	eventAttributes := attributes(t, dig(t, event, "attributes"))
	for key, want := range map[string]any{
		"flare.span_event_type": "exception",
		"exception.type":        "error",
		"exception.message":     "boom",
		"exception.handled":     true,
	} {
		if eventAttributes[key] != want {
			t.Errorf("event attribute %s = %v, want %v", key, eventAttributes[key], want)
		}
	}

	report := find(t, sentRequests, "/v1/errors")
	if report["trackingUuid"] != eventAttributes["exception.id"] {
		t.Errorf("exception.id = %v, want the report's trackingUuid %v",
			eventAttributes["exception.id"], report["trackingUuid"])
	}
}

func TestClient_TracerProvider_sampleRateZero(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithTraceSampleRate(0))

	_, span := client.TracerProvider().Tracer("test").Start(context.Background(), "GET /users")
	span.End()
	flush(t, client)

	if len(requests) != 0 {
		t.Fatal("a span was sent with sample rate 0")
	}
}

func TestClient_LogHandler(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithServiceName("shop"), WithTraceSampleRate(1))

	ctx, span := client.TracerProvider().Tracer("test").Start(context.Background(), "GET /users")
	logger := slog.New(client.LogHandler()).With("user", 42)
	logger.DebugContext(ctx, "below the default level")
	logger.WarnContext(ctx, "stock is low", "product", "coffee")
	span.End()
	flush(t, client)

	logs := find(t, drain(requests), "/v1/logs")

	resource := attributes(t, dig(t, logs, "resourceLogs", 0, "resource", "attributes"))
	if resource["service.name"] != "shop" {
		t.Errorf("resource attributes = %v", resource)
	}
	if name := dig(t, logs, "resourceLogs", 0, "scopeLogs", 0, "scope", "name"); name != scopeName {
		t.Errorf("scope name = %v", name)
	}

	records := dig(t, logs, "resourceLogs", 0, "scopeLogs", 0, "logRecords").([]any)
	if len(records) != 1 {
		t.Fatalf("got %d log records, want only the warning", len(records))
	}
	record := records[0]

	for key, want := range map[string]any{
		"severityNumber": float64(13),
		"severityText":   "WARN",
		"traceId":        span.SpanContext().TraceID().String(),
		"spanId":         span.SpanContext().SpanID().String(),
	} {
		if got := dig(t, record, key); got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	if body := dig(t, record, "body", "stringValue"); body != "stock is low" {
		t.Errorf("body = %v", body)
	}
	recordAttributes := attributes(t, dig(t, record, "attributes"))
	if recordAttributes["user"] != "42" || recordAttributes["product"] != "coffee" {
		t.Errorf("attributes = %v, want user 42 as a decimal string and product coffee", recordAttributes)
	}
}

func TestClient_LogHandler_logLevel(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithLogLevel(slog.LevelDebug))

	slog.New(client.LogHandler()).WithGroup("request").Debug("cache miss", "key", "users")
	flush(t, client)

	record := dig(t, find(t, drain(requests), "/v1/logs"), "resourceLogs", 0, "scopeLogs", 0, "logRecords", 0)
	if dig(t, record, "severityNumber") != float64(5) {
		t.Errorf("severityNumber = %v, want 5", dig(t, record, "severityNumber"))
	}
}

func TestClient_disabledSendsNoTelemetry(t *testing.T) {
	t.Parallel()

	client, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, span := client.TracerProvider().Tracer("test").Start(context.Background(), "GET /users")
	if !span.SpanContext().IsValid() {
		t.Error("a disabled client must still hand out working spans")
	}
	span.End()
	slog.New(client.LogHandler()).Error("boom")

	if err := client.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func TestRecordOnSpan_marksPanicsAsErrors(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithTraceSampleRate(1))

	ctx, span := client.TracerProvider().Tracer("test").Start(context.Background(), "job")
	func() {
		defer func() { client.ReportPanic(ctx, recover()) }()
		brew()
	}()
	span.End()
	flush(t, client)

	sent := dig(t, find(t, drain(requests), "/v1/traces"), "resourceSpans", 0, "scopeSpans", 0, "spans", 0)
	if code := dig(t, sent, "status", "code"); code != float64(2) {
		t.Errorf("span status code = %v, want 2 (error)", code)
	}
	if handled := attributes(t, dig(t, sent, "events", 0, "attributes"))["exception.handled"]; handled != false {
		t.Errorf("exception.handled = %v, want false", handled)
	}
}

// remoteParent is what a traceparent header with the sampled flag gives.
func remoteParent() context.Context {
	return trace.ContextWithRemoteSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1},
		SpanID:     trace.SpanID{1},
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	}))
}

func TestClient_TracerProvider_remoteParent(t *testing.T) {
	t.Parallel()

	t.Run("cannot force sampling", func(t *testing.T) {
		t.Parallel()

		client, requests := newTestClient(t, http.StatusCreated, WithTraceSampleRate(0))

		_, span := client.TracerProvider().Tracer("test").Start(remoteParent(), "GET /users")
		span.End()
		flush(t, client)

		if len(requests) != 0 {
			t.Fatal("a caller forced a span with sample rate 0")
		}
	})

	t.Run("is followed when trusted", func(t *testing.T) {
		t.Parallel()

		client, requests := newTestClient(t, http.StatusCreated, WithTraceSampleRate(0), WithTrustedTraceParent())

		_, span := client.TracerProvider().Tracer("test").Start(remoteParent(), "GET /users")
		span.End()
		flush(t, client)

		if len(requests) != 1 {
			t.Fatalf("got %d requests, want the span of the trusted trace", len(requests))
		}
	})
}

func TestClient_Report_linksToTheTrace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		rate        float64
		ctx         func(client *Client) context.Context
		wantLinks   bool
		wantSampled bool
	}{
		{
			name: "a sampled span of the client",
			rate: 1,
			ctx: func(client *Client) context.Context {
				ctx, _ := client.TracerProvider().Tracer("test").Start(context.Background(), "job")

				return ctx
			},
			wantLinks:   true,
			wantSampled: true,
		},
		{
			name: "an unsampled span of the client",
			rate: 0,
			ctx: func(client *Client) context.Context {
				ctx, _ := client.TracerProvider().Tracer("test").Start(context.Background(), "job")

				return ctx
			},
			wantLinks: true,
		},
		{
			name: "a remote parent without a span of the client",
			rate: 1,
			ctx: func(client *Client) context.Context {
				client.TracerProvider()

				return remoteParent()
			},
			wantLinks: true,
		},
		{
			name: "a sampled span of another tracer provider",
			rate: 1,
			ctx: func(client *Client) context.Context {
				client.TracerProvider()
				ctx, _ := sdktrace.NewTracerProvider().Tracer("test").Start(context.Background(), "job")

				return ctx
			},
			wantLinks: true,
		},
		{
			name: "a context without a span",
			rate: 1,
			ctx:  func(*Client) context.Context { return context.Background() },
		},
		{
			name: "a nil context",
			rate: 1,
			ctx:  func(*Client) context.Context { return nil },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			client, requests := newTestClient(t, http.StatusCreated, WithTraceSampleRate(test.rate))
			ctx := test.ctx(client)
			client.Report(ctx, errors.New("boom"))
			flush(t, client)

			report := find(t, drain(requests), "/v1/errors")
			if !test.wantLinks {
				for _, key := range []string{"traceId", "spanId", "traceSampled"} {
					if value, sent := report[key]; sent {
						t.Errorf("%s = %v, want it left out", key, value)
					}
				}

				return
			}

			sc := trace.SpanContextFromContext(ctx)
			for key, want := range map[string]any{
				"traceId":      sc.TraceID().String(),
				"spanId":       sc.SpanID().String(),
				"traceSampled": test.wantSampled,
			} {
				if report[key] != want {
					t.Errorf("%s = %v, want %v", key, report[key], want)
				}
			}
		})
	}
}
