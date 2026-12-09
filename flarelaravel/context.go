package flarelaravel

import (
	"context"
	"os"

	"go.laravel.com/queue"
	"go.laravel.com/web"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	flare "github.com/spatie/flare-client-go"
)

// contextAttributes describes what the application was doing in ctx: a
// request, a queued job, or a command.
func contextAttributes(ctx context.Context, client *flare.Client) map[string]any {
	if r, ok := ctx.(*web.Request); ok {
		return requestAttributes(client, r)
	}

	if attempt := attemptOf(ctx); attempt != nil {
		return map[string]any{
			"flare.entry_point.type":               "queue",
			"flare.entry_point.value":              attempt.Name(),
			"flare.entry_point.handler.identifier": attempt.Name(),
			"laravel.job.name":                     attempt.Name(),
			"laravel.job.queue.name":               attempt.Queue(),
			"laravel.job.queue.connection_name":    attempt.Connection(),
			"laravel.job.attempts":                 attempt.Number(),
		}
	}

	if command := commandName(); command != "" {
		return map[string]any{
			"flare.entry_point.type":               "cli",
			"flare.entry_point.value":              command,
			"flare.entry_point.handler.identifier": command,
			"process.command":                      command,
		}
	}

	return nil
}

// attemptOf returns the job attempt of ctx, or nil outside a job.
// queue.AttemptOf panics there.
func attemptOf(ctx context.Context) (attempt *queue.Attempt) {
	defer func() {
		if recover() != nil {
			attempt = nil
		}
	}()

	return queue.AttemptOf(ctx)
}

func requestAttributes(client *flare.Client, r *web.Request) map[string]any {
	url := client.RedactURL(r.FullURL())

	attrs := map[string]any{
		"flare.entry_point.type":  "web",
		"flare.entry_point.value": url,
		"http.request.method":     r.Method,
		"url.full":                url,
		"url.path":                r.URL.Path,
		"server.address":          r.Hostname(),
	}
	if !client.CensorsClientIPs() {
		attrs["client.address"] = r.IP()
	}
	if agent := r.UserAgent(); agent != "" {
		attrs["user_agent.original"] = agent
	}
	if route := r.Route(); route.URI != "" {
		attrs["http.route"] = route.URI
		attrs["flare.entry_point.handler.identifier"] = r.Method + " " + route.URI
		if route.Handler != "" {
			attrs["flare.entry_point.handler.name"] = route.Handler
		}
	}

	return attrs
}

// commandName returns the command the process runs, such as "migrate". It
// is empty for the default command, which serves the application.
func commandName() string {
	if len(os.Args) < 2 {
		return ""
	}

	return os.Args[1]
}

// describeRequest is global middleware that adds Flare's request attributes
// to the span that Laravel starts for each request.
type describeRequest struct {
	client *flare.Client
}

func (d describeRequest) Handle(r *web.Request, next web.Next) *web.Response {
	span := trace.SpanFromContext(r)
	if !span.IsRecording() {
		return next(r)
	}

	// The route is only known after routing, and a panic must not skip this.
	defer func() {
		attrs := []attribute.KeyValue{attribute.String("flare.span_type", "request")}
		for key, value := range requestAttributes(d.client, r) {
			attrs = append(attrs, attribute.String(key, value.(string)))
		}
		span.SetAttributes(attrs...)
	}()

	return next(r)
}

// entryPoints is a span processor that marks the spans Laravel starts for
// queued jobs and commands, so Flare shows them as jobs and commands.
type entryPoints struct{}

func (entryPoints) OnStart(_ context.Context, span sdktrace.ReadWriteSpan) {
	if span.InstrumentationScope().Name != frameworkModule {
		return
	}

	name := span.Name()
	switch {
	case span.SpanKind() == trace.SpanKindConsumer:
		span.SetAttributes(
			attribute.String("flare.span_type", "job"),
			attribute.String("flare.entry_point.type", "queue"),
			attribute.String("flare.entry_point.value", name),
			attribute.String("flare.entry_point.handler.identifier", name),
			attribute.String("laravel.job.name", name),
		)
	case isCommandSpan(span):
		span.SetAttributes(
			attribute.String("flare.span_type", "command"),
			attribute.String("flare.entry_point.type", "cli"),
			attribute.String("flare.entry_point.value", name),
			attribute.String("flare.entry_point.handler.identifier", name),
			attribute.String("process.command", name),
		)
	}
}

// isCommandSpan reports whether span is the one Laravel starts for the
// command the process runs: a span named after the command, with no parent
// in this process.
func isCommandSpan(span sdktrace.ReadWriteSpan) bool {
	local := span.Parent().IsValid() && !span.Parent().IsRemote()

	return !local && span.SpanKind() == trace.SpanKindInternal && span.Name() == commandName()
}

func (entryPoints) OnEnd(sdktrace.ReadOnlySpan) {}

func (entryPoints) Shutdown(context.Context) error { return nil }

func (entryPoints) ForceFlush(context.Context) error { return nil }
