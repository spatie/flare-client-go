package flare

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/spatie/flare-client-go/internal/scope"
)

const (
	queueSize          = 100
	recoverFlushWindow = 2 * time.Second

	testErrorClass   = "FlareTestError"
	testErrorMessage = "This is an error to test if the integration with Flare works."
)

// Client sends errors, logs, and traces to Flare. Create one with [New] and
// call [Client.Shutdown] before the application exits.
type Client struct {
	cfg      config
	resource map[string]any

	queue chan queued
	// closing is closed when the client stops accepting reports. It is
	// closed from the start for a client without a key.
	closing   chan struct{}
	closeOnce sync.Once
	// done is closed when the worker has stopped.
	done   chan struct{}
	cancel context.CancelFunc

	otelMu         sync.Mutex
	tracerProvider *sdktrace.TracerProvider
	loggerProvider *sdklog.LoggerProvider
}

// queued is either an occurrence to send or a flush marker.
type queued struct {
	occurrence *occurrence
	flushed    chan<- struct{}
}

// New creates a client for the project with the given API key. A client with
// an empty key is disabled: it accepts every call and sends nothing.
func New(key string, opts ...Option) (*Client, error) {
	cfg := defaultConfig(key)
	for _, opt := range opts {
		opt(&cfg)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	// A failing error handler must never take the application down.
	handle := cfg.onError
	cfg.onError = func(err error) {
		defer func() { _ = recover() }()
		handle(err)
	}

	c := &Client{
		cfg:      cfg,
		resource: resourceAttributes(cfg),
		queue:    make(chan queued, queueSize),
		closing:  make(chan struct{}),
		done:     make(chan struct{}),
		cancel:   func() {},
	}
	if key == "" {
		c.closeOnce.Do(func() { close(c.closing) })
		close(c.done)

		return c, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	go c.work(ctx)

	return c, nil
}

// Report sends err to Flare as a handled error. It does not block: the
// report is sent in the background. A nil err is ignored.
//
// When ctx carries a span, the report gets its trace and span ID. Flare
// links the error to the trace when that span comes from
// [Client.TracerProvider] and is sampled.
func (c *Client) Report(ctx context.Context, err error, opts ...ReportOption) {
	if err == nil || !c.enabled() {
		return
	}
	defer c.guard("reporting an error")

	o := newOccurrence(c.attributes(ctx), inspectError(err), err.Error(), callers(1), false, opts)
	recordOnSpan(ctx, o)
	c.linkToTrace(ctx, o)
	c.enqueue(o)
}

// ReportPanic sends a recovered panic value to Flare as an unhandled error.
// Call it from the deferred function that recovered the panic, so the stack
// trace still points to where the panic happened.
func (c *Client) ReportPanic(ctx context.Context, recovered any, opts ...ReportOption) {
	if recovered == nil || !c.enabled() {
		return
	}
	defer c.guard("reporting a panic")

	info := errorInfo{class: "panic"}
	if err, ok := recovered.(error); ok {
		info = inspectError(err)
	}

	o := newOccurrence(c.attributes(ctx), info, fmt.Sprint(recovered), callers(1), true, opts)
	recordOnSpan(ctx, o)
	c.linkToTrace(ctx, o)
	c.enqueue(o)
}

// SendTestReport sends a test error to Flare and waits for the answer. Use
// it to check your setup: it returns why sending failed, such as [ErrNoKey]
// or an [*HTTPError] for a wrong API key.
func (c *Client) SendTestReport(ctx context.Context, opts ...ReportOption) error {
	if c.cfg.key == "" {
		return ErrNoKey
	}

	o := newOccurrence(c.attributes(ctx), errorInfo{class: testErrorClass}, testErrorMessage, callers(1), false, opts)
	c.linkToTrace(ctx, o)

	return c.send(ctx, c.buildReport(o))
}

// Recover reports a panic to Flare, waits up to two seconds for it to be
// sent, and panics again. It must be deferred directly:
//
//	defer client.Recover(ctx)
func (c *Client) Recover(ctx context.Context) {
	recovered := recover()
	if recovered == nil {
		return
	}
	c.ReportPanic(ctx, recovered)

	// The panic may come from a cancelled request, and ctx may be nil.
	parent := context.Background() //nolint:contextcheck // only kept when ctx is nil
	if ctx != nil {
		parent = context.WithoutCancel(ctx)
	}

	flushCtx, cancel := context.WithTimeout(parent, recoverFlushWindow)
	if err := c.Flush(flushCtx); err != nil {
		c.cfg.onError(fmt.Errorf("flare: flushing after a panic: %w", err))
	}
	cancel()

	panic(recovered)
}

// Flush waits until every error, log, and span recorded so far is sent, or
// until ctx is done.
func (c *Client) Flush(ctx context.Context) error {
	return errors.Join(c.flushReports(ctx), c.flushOTel(ctx))
}

func (c *Client) flushReports(ctx context.Context) error {
	if !c.enabled() {
		return nil
	}

	flushed := make(chan struct{})

	select {
	case c.queue <- queued{flushed: flushed}:
	case <-c.closing:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}

	select {
	case <-flushed:
		return nil
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown sends what is still queued and stops the client. It waits until
// that is done or until ctx is done, so pass a context with a deadline.
// When ctx is done first, the rest is dropped. Calls after Shutdown do
// nothing.
func (c *Client) Shutdown(ctx context.Context) error {
	c.closeOnce.Do(func() { close(c.closing) })
	defer c.cancel()

	var err error
	select {
	case <-c.done:
	case <-ctx.Done():
		err = ctx.Err()
	}

	return errors.Join(err, c.shutdownOTel(ctx))
}

// CensorsClientIPs reports whether [WithCensoredClientIPs] is set. The
// integrations use it.
func (c *Client) CensorsClientIPs() bool {
	return c.cfg.censorIPs
}

// enabled reports whether the client still accepts data.
func (c *Client) enabled() bool {
	select {
	case <-c.closing:
		return false
	default:
		return true
	}
}

func (c *Client) enqueue(o *occurrence) {
	select {
	case c.queue <- queued{occurrence: o}:
	default:
		c.cfg.onError(ErrQueueFull)
	}
}

// guard keeps a panic inside the client from reaching the application.
// attributes returns the attributes that ctx gives a report.
func (c *Client) attributes(ctx context.Context) map[string]any {
	attrs := map[string]any{}
	for _, resolve := range c.cfg.resolvers {
		maps.Copy(attrs, c.resolve(ctx, resolve))
	}
	maps.Copy(attrs, scope.Attributes(ctx))

	return attrs
}

// resolve keeps a panic in the application's function away from the report.
func (c *Client) resolve(ctx context.Context, resolve func(context.Context) map[string]any) map[string]any {
	defer c.guard("reading context attributes")

	return resolve(ctx)
}

func (c *Client) guard(doing string) {
	if recovered := recover(); recovered != nil {
		c.cfg.onError(fmt.Errorf("flare: panic while %s: %v", doing, recovered))
	}
}

func (c *Client) work(ctx context.Context) {
	defer close(c.done)

	dropped := 0
	defer func() {
		if dropped > 0 {
			c.cfg.onError(fmt.Errorf("flare: %d reports dropped at shutdown", dropped))
		}
	}()

	for {
		select {
		case item := <-c.queue:
			dropped += c.handle(ctx, item)
		case <-c.closing:
			// Send what is still queued, then stop.
			for {
				select {
				case item := <-c.queue:
					dropped += c.handle(ctx, item)
				default:
					return
				}
			}
		}
	}
}

// handle sends one queued item. It returns 1 when it dropped a report
// because Shutdown ran out of time.
func (c *Client) handle(ctx context.Context, item queued) int {
	if item.flushed != nil {
		close(item.flushed)

		return 0
	}
	if ctx.Err() != nil {
		return 1
	}

	defer c.guard("sending a report")

	if err := c.send(ctx, c.buildReport(item.occurrence)); err != nil {
		c.cfg.onError(err)
	}

	return 0
}
