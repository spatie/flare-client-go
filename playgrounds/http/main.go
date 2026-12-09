// A small net/http app to try the Flare client by hand. Each route tries
// one feature.
package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/trace"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarehttp"
)

const addr = "127.0.0.1:3000"

type app struct {
	client *flare.Client
	logger *slog.Logger
	tracer trace.Tracer
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	opts := []flare.Option{
		flare.WithServiceName("playground-http"),
		flare.WithStage("local"),
		flare.WithTraceSampleRate(1),
		flare.WithErrorHandler(func(err error) { fmt.Fprintln(os.Stderr, err) }),
	}
	if url := os.Getenv("FLARE_URL"); url != "" {
		opts = append(opts, flare.WithEndpoint(url))
	}

	client, err := flare.New(os.Getenv("FLARE_KEY"), opts...)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Shutdown(ctx)
	}()

	a := app{
		client: client,
		logger: slog.New(slog.NewMultiHandler(slog.NewTextHandler(os.Stderr, nil), client.LogHandler())),
		tracer: client.TracerProvider().Tracer("playground"),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /error", a.reportError)
	mux.HandleFunc("GET /panic", a.panic)
	mux.HandleFunc("GET /log", a.log)
	mux.HandleFunc("GET /slow", a.slow)
	mux.HandleFunc("GET /users/{id}", a.showUser)

	server := &http.Server{
		Addr:              addr,
		Handler:           flarehttp.Middleware(client)(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	if os.Getenv("FLARE_KEY") == "" {
		a.logger.Warn("FLARE_KEY is empty, so nothing is sent to Flare")
	}
	a.logger.Info("listening on http://" + addr)

	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

func (a app) home(w http.ResponseWriter, _ *http.Request) {
	_, _ = fmt.Fprintln(w, "Try /error, /panic, /log, /slow and /users/7")
}

// reportError sends a handled error with extra data.
func (a app) reportError(w http.ResponseWriter, r *http.Request) {
	ctx := flare.ContextWithAttributes(r.Context(), map[string]any{"user.id": "42"})

	err := fmt.Errorf("charging the card: %w", errors.New("the payment provider is down"))
	a.client.Report(ctx, err, flare.WithContext("order", map[string]any{"id": 1234}))

	http.Error(w, "reported an error", http.StatusInternalServerError)
}

// panic lets the middleware report an unhandled error.
func (a app) panic(http.ResponseWriter, *http.Request) {
	var order *struct{ total int }

	_ = order.total
}

// log sends log records that Flare links to the trace of the request.
func (a app) log(w http.ResponseWriter, r *http.Request) {
	a.logger.InfoContext(r.Context(), "order placed", "order", 1234, "total", 59.90)
	a.logger.WarnContext(r.Context(), "stock is low", "product", "desk lamp")

	_, _ = fmt.Fprintln(w, "logged two records")
}

// slow makes a trace with child spans.
func (a app) slow(w http.ResponseWriter, r *http.Request) {
	ctx, span := a.tracer.Start(r.Context(), "load dashboard")
	defer span.End()

	for _, step := range []string{"load orders", "load products", "render"} {
		_, child := a.tracer.Start(ctx, step)
		time.Sleep(80 * time.Millisecond)
		child.End()
	}

	_, _ = fmt.Fprintln(w, "done")
}

// showUser shows a route with a parameter: Flare groups by /users/{id}.
func (a app) showUser(w http.ResponseWriter, r *http.Request) {
	_, _ = fmt.Fprintf(w, "user %s\n", html.EscapeString(r.PathValue("id")))
}
