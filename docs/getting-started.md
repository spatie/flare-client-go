# Getting started

> This package is in early development. The API can still change.

- **Errors** go to Flare's ingestion API, with stack traces and code snippets.
- **Logs and traces** use [OpenTelemetry](https://opentelemetry.io) and are sent as OTLP.
- Errors and logs are linked to the trace they happened in, when that trace is sampled. An error only links to a trace that the client's own `TracerProvider` sends.

## Requirements

- Go 1.26 or later.
- Go 1.27 or later for the [Laravel Go integration](laravel-go.md).
- A Flare project. Logs and traces need the project's **private** API key.

## Installation

```sh
go get github.com/spatie/flare-client-go
```

## Create a client

```go
client, err := flare.New(os.Getenv("FLARE_KEY"),
	flare.WithServiceName("shop"),
	flare.WithStage("production"),
)
if err != nil {
	log.Fatal(err)
}

defer func() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = client.Shutdown(ctx)
}()
```

`Shutdown` sends what is still queued. Give it a deadline, or it waits as long as Flare takes to answer.

A client with an empty key sends nothing. You do not need extra checks for local development.

## Check your setup

`SendTestReport` sends a test error to Flare and waits for the answer. Call it once to see that your key works:

```go
if err := client.SendTestReport(ctx); err != nil {
	log.Fatal(err)
}
```

The error tells you why sending failed. It is `flare.ErrNoKey` for a client without a key, and a `*flare.HTTPError` with status 401 or 403 for a wrong key.

## Report errors

```go
if err := chargeCard(ctx, order); err != nil {
	client.Report(ctx, err)
}
```

`Report` does not block. The report is sent in the background.

To report a panic and then let it continue:

```go
defer client.Recover(ctx)
```

To attach your own data to one error:

```go
client.Report(ctx, err, flare.WithContext("payment", map[string]any{"provider": "mollie"}))
```

Flare shows the data on the error page, in a group with the name you gave.

To give an error a name of your own:

```go
client.Report(ctx, err, flare.WithClass("PaymentFailed"))
```

To attach your own data to every error reported with a context:

```go
ctx = flare.AttachContext(ctx, "order", map[string]any{"id": order.ID})
```

To attach your own data to every error:

```go
client, err := flare.New(os.Getenv("FLARE_KEY"),
	flare.WithGlobalContext("deployment", map[string]any{"region": "eu-west-1"}))
```

When two groups have the same name, the one for the error wins, then the one of the context.

For the attributes Flare knows, such as `user.id`, use `flare.WithAttribute` and `flare.ContextWithAttributes`:

```go
ctx = flare.ContextWithAttributes(ctx, map[string]any{"user.id": user.ID})
```

## Send logs

`LogHandler` returns a standard `slog.Handler`:

```go
logger := slog.New(client.LogHandler())
logger.InfoContext(ctx, "order placed", "order", order.ID)
```

To keep your current log output as well:

```go
logger := slog.New(slog.NewMultiHandler(slog.NewTextHandler(os.Stderr, nil), client.LogHandler()))
```

## Send traces

`TracerProvider` returns an OpenTelemetry tracer provider:

```go
tracer := client.TracerProvider().Tracer("shop")

ctx, span := tracer.Start(ctx, "import products")
defer span.End()
```

Any library with OpenTelemetry instrumentation works with it.

## Options

| Option | Use | Default |
|---|---|---|
| `WithServiceName` | Name of the application. | name of the binary |
| `WithServiceVersion` | Version of the application. | none |
| `WithStage` | Stage, such as `production`. | none |
| `WithTraceSampleRate` | Share of traces to send, from 0 to 1. | `0.1` |
| `WithTrustedTraceParent` | Follow the sampling decision of an incoming `traceparent` header. | not trusted |
| `WithCensoredClientIPs` | Do not send the IP address of the client that made a request. | IP is sent |
| `WithContextAttributes` | Function that reads attributes for each reported error from its context, such as the logged-in user. | none |
| `WithSpanProcessor` | Add an OpenTelemetry span processor to the tracer provider. | none |
| `WithLogLevel` | Lowest log level that `LogHandler` sends. | `slog.LevelInfo` |
| `WithApplicationModules` | Module paths that count as application code in stack traces. | main module |
| `WithErrorHandler` | Function called when sending to Flare fails. | failures are ignored |
| `WithHTTPClient` | HTTP client used to send data. | 10 second timeout, no redirects |
| `WithEndpoint` | Base URL of the Flare ingestion API. | `https://ingress.flareapp.io` |

## Good to know

- **Most Go errors have no useful type.** Flare shows the type of the error, such as `*fs.PathError`. Errors made with `errors.New` and `fmt.Errorf` all share one type, so they show as `error`. Use `WithClass` to name them.
- **Wrapped errors show as previous exceptions.** When the reported error wraps other errors, Flare shows them below it, the direct cause first. Each one shows its own type and message. An error without a type of its own, such as one made by `errors.New` or a `fmt.Errorf` layer, shows as `error`. An error made by `errors.Join`, or by `fmt.Errorf` with several `%w`, is the last one shown: the errors inside it are not followed. Wrapped errors have no stack trace of their own. Flare keeps the first five.
- **Go errors have no stack trace.** The stack trace of a report shows where `Report` was called, not where the error was created. Report an error close to where it happens. Panics do show the place of the panic.
- **Code snippets need the source files.** Flare shows them when the Go source is on the machine that runs the binary. In most production images it is not.
- **`Report`, logging and tracing never block.** If Flare is slow or down, reports are dropped. `Recover`, `Flush` and `Shutdown` do wait.
- **Failures are silent by default.** A wrong API key gives no sign. Use `WithErrorHandler` to see why sending fails. Check for `flare.ErrQueueFull` with `errors.Is` and for `*flare.HTTPError` with `errors.As`. The handler is called from several goroutines and must not block.
- **Large values are cut.** Messages are cut at 10,000 bytes and attribute values at 16,000 bytes. A report that is still over Flare's size limit is not sent.
- **Attributes must be JSON values.** A value that JSON cannot hold, such as a function, is sent as text.
- **An incoming `traceparent` header cannot force a trace.** The client keeps the trace ID, but applies its own sample rate. If only your own services can reach the application, use `WithTrustedTraceParent` to follow their decision.
- **Redirects are not followed.** A redirect would carry the API key to another host. Keep that behavior in your own HTTP client.
