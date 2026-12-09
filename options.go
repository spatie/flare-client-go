package flare

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const (
	defaultEndpoint = "https://ingress.flareapp.io"
	sendTimeout     = 10 * time.Second
)

type config struct {
	key            string
	endpoint       string
	httpClient     *http.Client
	serviceName    string
	serviceVersion string
	stage          string
	framework      string
	frameworkVer   string
	appModules     []string
	sampleRate     float64
	trustRemote    bool
	censorIPs      bool
	censoredQuery  []string
	spanProcessors []sdktrace.SpanProcessor
	resolvers      []func(context.Context) map[string]any
	logLevel       slog.Leveler
	onError        func(error)
}

func defaultConfig(key string) config {
	cfg := config{
		key:      key,
		endpoint: defaultEndpoint,
		httpClient: &http.Client{
			Timeout: sendTimeout,
			// A redirect would carry the API key and the data to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		serviceName:   filepath.Base(os.Args[0]),
		sampleRate:    0.1,
		censoredQuery: defaultCensoredQueryKeys,
		logLevel:      slog.LevelInfo,
		onError:       func(error) {},
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Path != "" {
		cfg.appModules = []string{info.Main.Path}
	}

	return cfg
}

func (c config) validate() error {
	endpoint, err := url.Parse(c.endpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return fmt.Errorf("flare: endpoint %q is not an http or https URL", c.endpoint)
	}
	// Written this way so that NaN fails too.
	if !(c.sampleRate >= 0 && c.sampleRate <= 1) {
		return fmt.Errorf("flare: trace sample rate %v is not between 0 and 1", c.sampleRate)
	}
	if c.httpClient == nil {
		return errors.New("flare: http client is nil")
	}
	if c.logLevel == nil {
		return errors.New("flare: log level is nil")
	}
	if c.onError == nil {
		return errors.New("flare: error handler is nil")
	}
	if slices.ContainsFunc(c.resolvers, func(resolve func(context.Context) map[string]any) bool { return resolve == nil }) {
		return errors.New("flare: context attributes function is nil")
	}

	return nil
}

// Option configures a [Client].
type Option func(*config)

// WithEndpoint sets the base URL of the Flare ingestion API.
func WithEndpoint(url string) Option {
	return func(c *config) { c.endpoint = url }
}

// WithHTTPClient sets the HTTP client used to send data to Flare. The
// default client does not follow redirects, because a redirect would carry
// the API key to another host. Keep that in your own client.
func WithHTTPClient(client *http.Client) Option {
	return func(c *config) { c.httpClient = client }
}

// WithServiceName sets the application name. It defaults to the name of the
// running binary.
func WithServiceName(name string) Option {
	return func(c *config) { c.serviceName = name }
}

// WithServiceVersion sets the application version.
func WithServiceVersion(version string) Option {
	return func(c *config) { c.serviceVersion = version }
}

// WithStage sets the stage the application runs in, such as "production".
func WithStage(stage string) Option {
	return func(c *config) { c.stage = stage }
}

// WithFramework sets the framework the application is built with. Framework
// integrations call this for you.
func WithFramework(name, version string) Option {
	return func(c *config) { c.framework, c.frameworkVer = name, version }
}

// WithApplicationModules sets the Go module paths whose stack frames count
// as application code. It defaults to the main module of the binary.
func WithApplicationModules(paths ...string) Option {
	return func(c *config) { c.appModules = paths }
}

// WithTraceSampleRate sets the share of traces that is sent to Flare, from 0
// to 1. It defaults to 0.1, one trace in ten.
func WithTraceSampleRate(rate float64) Option {
	return func(c *config) { c.sampleRate = rate }
}

// WithTrustedTraceParent makes the client follow the sampling decision in
// an incoming traceparent header. Without it, anyone who can send a request
// could force every request to be traced. Use it when only your own
// services can reach the application.
func WithTrustedTraceParent() Option {
	return func(c *config) { c.trustRemote = true }
}

// WithCensoredClientIPs stops the integrations from sending the IP address
// of the client that made a request. By default they send it, like Flare's
// other clients.
func WithCensoredClientIPs() Option {
	return func(c *config) { c.censorIPs = true }
}

// WithCensoredQueryParameters adds query parameters of a URL that are
// sensitive. The integrations replace their values by REDACTED. The letter
// case of a name does not matter.
//
// These names are always sensitive: "token", "access_token", "password",
// "secret", "key" and "api_key". So are signed URL parameters, such as
// X-Amz-Signature.
func WithCensoredQueryParameters(names ...string) Option {
	return func(c *config) { c.censoredQuery = append(slices.Clone(c.censoredQuery), names...) }
}

// WithGlobalContext adds a group of custom data to each reported error. See
// [WithContext]. A group with the same name from [AttachContext] or
// [WithContext] wins over this one.
func WithGlobalContext(name string, values map[string]any) Option {
	attributes := map[string]any{contextPrefix + name: maps.Clone(values)}

	return WithContextAttributes(func(context.Context) map[string]any { return attributes })
}

// WithContextAttributes adds attributes to each reported error. The client
// calls resolve with the context of the report, so resolve can read what the
// context carries, such as the logged-in user. Attributes from
// [ContextWithAttributes] and [WithAttribute] win over these.
func WithContextAttributes(resolve func(ctx context.Context) map[string]any) Option {
	return func(c *config) { c.resolvers = append(c.resolvers, resolve) }
}

// WithSpanProcessor adds an OpenTelemetry span processor to the client's
// tracer provider. Use it to change or watch spans before they are sent.
func WithSpanProcessor(processor sdktrace.SpanProcessor) Option {
	return func(c *config) { c.spanProcessors = append(c.spanProcessors, processor) }
}

// WithLogLevel sets the lowest log level that is sent to Flare. It defaults
// to [slog.LevelInfo].
func WithLogLevel(level slog.Leveler) Option {
	return func(c *config) { c.logLevel = level }
}

// WithErrorHandler sets a function that is called when the client fails to
// send data to Flare. By default these failures are ignored. See
// [ErrQueueFull] and [HTTPError] for errors you can check for.
//
// The function is called from several goroutines and must not block.
func WithErrorHandler(handle func(error)) Option {
	return func(c *config) { c.onError = handle }
}

// Grouping tells Flare how to group occurrences of an error.
type Grouping string

// The groupings Flare supports. Without one, Flare groups by error type and
// the top application frame.
const (
	GroupByClass             Grouping = "exception_class"
	GroupByMessage           Grouping = "exception_message"
	GroupByMessageAndClass   Grouping = "exception_message_and_class"
	GroupByStackTraceAndCode Grouping = "full_stacktrace_and_exception_class_and_code"
)

type reportConfig struct {
	attributes map[string]any
	grouping   Grouping
	stack      []byte
	class      string
	skipped    []string
}

// ReportOption customizes a single error report.
type ReportOption func(*reportConfig)

// WithAttribute adds an attribute to the report. Use it for the names Flare
// knows, such as "user.id". Flare does not show other names on the error
// page: use [WithContext] for your own data.
func WithAttribute(key string, value any) ReportOption {
	return func(c *reportConfig) {
		if c.attributes == nil {
			c.attributes = map[string]any{}
		}
		c.attributes[key] = value
	}
}

// customContext is the attribute Flare shows as custom context. A group is
// carried as its own attribute, so that one with the same name can replace
// it, and buildReport joins the groups.
const (
	customContext = "context.custom"
	contextPrefix = customContext + "."
)

// WithContext adds a group of custom data to the report. Flare shows it on
// the error page under name:
//
//	client.Report(ctx, err, flare.WithContext("payment", map[string]any{"provider": "mollie"}))
func WithContext(name string, values map[string]any) ReportOption {
	return WithAttribute(contextPrefix+name, values)
}

// WithGrouping overrides how Flare groups this error.
func WithGrouping(grouping Grouping) ReportOption {
	return func(c *reportConfig) { c.grouping = grouping }
}

// WithClass sets the name Flare shows for the error, such as
// "PaymentFailed". By default that is the type of the error, or "error"
// for errors made with errors.New and fmt.Errorf, whose type says nothing.
func WithClass(name string) ReportOption {
	return func(c *reportConfig) { c.class = name }
}

// WithSkippedFrames drops the frames at the top of the stack trace whose
// function name starts with one of the prefixes, such as "go.laravel.com".
// Use it when you report errors from a hook, so the stack trace starts at
// the code that called the framework and not at the framework itself.
func WithSkippedFrames(prefixes ...string) ReportOption {
	return func(c *reportConfig) { c.skipped = append(c.skipped, prefixes...) }
}

// WithStackTrace sets the stack trace of the report, in the format of
// [runtime/debug.Stack]. Use it when the error happened somewhere other than
// where it is reported, such as a panic recovered by a framework.
//
// Only pass a stack trace that your own process produced. Flare receives the
// source lines around each frame, read from the Go files the trace names.
func WithStackTrace(stack []byte) ReportOption {
	return func(c *reportConfig) { c.stack = stack }
}
