// Package flarelaravel integrates Flare with the Laravel Go framework
// (go.laravel.com). It sends the application's errors, logs, and traces to
// Flare.
//
// Wrap the application's options in main.go:
//
//	laravel.Run(flarelaravel.Install(bootstrap.Options()))
//
// The package reads its settings from the environment:
//
//   - FLARE_KEY: the project's private API key. Without it nothing is sent.
//   - FLARE_TRACE_SAMPLE_RATE: the share of traces to send, from 0 to 1.
//   - FLARE_URL: the base URL of the Flare ingestion API.
package flarelaravel

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/web"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/embedded"
	"go.opentelemetry.io/otel/trace/noop"

	flare "github.com/spatie/flare-client-go"
)

const (
	frameworkModule = "go.laravel.com"
	// hookFrame is the report hook itself, which is never where an error
	// happened.
	hookFrame = "github.com/spatie/flare-client-go/flarelaravel.(*Package).report"
)

// Install returns options with Flare installed: the package is added, and
// traces go to Flare instead of the exporter that the OTEL_* variables
// configure. A TracerProvider that options already sets is kept. In that
// case use [New] and call [Package.Shutdown] yourself.
//
// The opts are applied after the settings from the environment.
func Install(options laravel.Options, opts ...flare.Option) laravel.Options {
	pkg := New(opts...)

	options.Packages = append(slices.Clone(options.Packages), pkg)
	if options.TracerProvider == nil {
		options.TracerProvider = pkg.TracerProvider()
	}

	return options
}

// Package is the Laravel package that reports to Flare. Most applications
// use [Install] instead of creating one.
type Package struct {
	opts []flare.Option

	mu     sync.Mutex
	client *flare.Client

	locations locations
}

var _ laravel.Package = (*Package)(nil)

// New returns a package to list in [laravel.Options.Packages]. Also set
// [laravel.Options.TracerProvider] to [Package.TracerProvider]: it sends the
// traces, and it is what flushes Flare when the application stops. If you
// set another tracer provider, call [Package.Shutdown] before the
// application exits.
func New(opts ...flare.Option) *Package {
	return &Package{opts: opts}
}

// Register hooks Flare into the application's errors, logs, and requests,
// and adds the flare:test command.
func (p *Package) Register(app *laravel.Registrar) error {
	client, err := p.start(app)
	if err != nil {
		return err
	}

	app.Errors(web.Errors{Report: p.report})
	app.LogHandler(func(next slog.Handler) slog.Handler {
		return slog.NewMultiHandler(next, &p.locations, web.LogHandler(client.LogHandler()))
	})
	app.Middleware(func(m *laravel.Middleware) {
		m.Global.Prepend(describeRequest{client: client})
	})
	app.Commands(testCommand{pkg: p})

	return nil
}

// Shutdown sends what is still queued and stops Flare. It waits until that
// is done or until ctx is done. You only need to call it when the
// application does not use [Package.TracerProvider], because Laravel then
// has nothing to shut Flare down with.
func (p *Package) Shutdown(ctx context.Context) error {
	if client := p.started(); client != nil {
		return client.Shutdown(ctx)
	}

	return nil
}

// TracerProvider returns a tracer provider that sends spans to Flare. The
// application shuts it down when it stops, which flushes everything that
// still waits to be sent.
func (p *Package) TracerProvider() trace.TracerProvider {
	return tracerProvider{pkg: p}
}

// start creates the client the first time Laravel registers the package.
func (p *Package) start(app *laravel.Registrar) (*flare.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.client != nil {
		return p.client, nil
	}

	env, cfg := app.Env(), app.Config()

	opts := []flare.Option{
		flare.WithServiceName(cfg.App.Name),
		flare.WithStage(string(cfg.App.Env)),
		flare.WithFramework("laravel-go", frameworkVersion()),
		flare.WithSpanProcessor(entryPoints{}),
		flare.WithContextAttributes(userAttributes),
	}
	if url := env.String("FLARE_URL", ""); url != "" {
		opts = append(opts, flare.WithEndpoint(url))
	}
	if _, set := env.Lookup("FLARE_TRACE_SAMPLE_RATE"); set {
		opts = append(opts, flare.WithTraceSampleRate(env.Value("FLARE_TRACE_SAMPLE_RATE", 0, parseRate)))
	}

	client, err := flare.New(env.String("FLARE_KEY", ""), append(opts, p.opts...)...)
	if err != nil {
		return nil, err
	}
	p.client = client

	return client, nil
}

func (p *Package) started() *flare.Client {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.client
}

// report is Laravel's report hook. It runs for server errors, recovered
// panics, and failed commands, jobs, and scheduled tasks.
func (p *Package) report(ctx context.Context, err error) {
	client := p.started()
	if client == nil {
		return
	}

	var opts []flare.ReportOption
	for key, value := range contextAttributes(ctx, client) {
		opts = append(opts, flare.WithAttribute(key, value))
	}

	if panicked, ok := errors.AsType[*web.PanicError](err); ok {
		client.ReportPanic(ctx, panicked.Value, append(opts, flare.WithStackTrace(panicked.Stack))...)

		return
	}

	// A returned error has no stack of its own, so Flare must not group by
	// stack. Laravel's location is the best place to show. Without one, the
	// stack of this hook starts at the code that reported the error.
	opts = append(opts, flare.WithGrouping(flare.GroupByMessageAndClass))
	if location := p.locations.take(err.Error()); location != "" {
		opts = append(opts, flare.WithStackTrace(frameAt(handlerName(ctx), location)))
	} else {
		opts = append(opts, flare.WithSkippedFrames(hookFrame, frameworkModule))
	}

	client.Report(ctx, err, opts...)
}

// frameAt returns a stack trace of one frame, in the format of
// runtime/debug.Stack. location is a file and line: "/app/web.go:12".
func frameAt(function, location string) []byte {
	return []byte(function + "(...)\n\t" + location + "\n")
}

// handlerName returns the function that handles the request or job of ctx,
// or "" when it is unknown.
func handlerName(ctx context.Context) string {
	if r, ok := ctx.(*web.Request); ok {
		return r.Route().Handler
	}
	if attempt := attemptOf(ctx); attempt != nil {
		return attempt.Name() + ".Handle"
	}

	return ""
}

func parseRate(value string) (float64, error) {
	rate, err := strconv.ParseFloat(value, 64)
	if err != nil || rate < 0 || rate > 1 {
		return 0, errors.New("isn't a number from 0 to 1")
	}

	return rate, nil
}

func frameworkVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path == frameworkModule {
			return dep.Version
		}
	}

	return ""
}

// tracerProvider hands out Flare's tracers. Laravel needs the provider in
// its options before it registers the package, which is when the client is
// created, so the provider looks the client up on each call.
type tracerProvider struct {
	embedded.TracerProvider

	pkg *Package
}

func (t tracerProvider) Tracer(name string, opts ...trace.TracerOption) trace.Tracer {
	if client := t.pkg.started(); client != nil {
		return client.TracerProvider().Tracer(name, opts...)
	}

	return noop.NewTracerProvider().Tracer(name, opts...)
}

// Shutdown is called by Laravel when the application stops.
func (t tracerProvider) Shutdown(ctx context.Context) error {
	return t.pkg.Shutdown(ctx)
}
