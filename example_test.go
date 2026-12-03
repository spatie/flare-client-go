package flare_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarehttp"
)

func Example() {
	client, err := flare.New(os.Getenv("FLARE_KEY"), flare.WithStage("production"))
	if err != nil {
		panic(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Shutdown(ctx)
	}()

	ctx := context.Background()

	// Errors.
	client.Report(ctx, errors.New("payment failed"))

	// Logs.
	logger := slog.New(slog.NewMultiHandler(slog.NewTextHandler(os.Stderr, nil), client.LogHandler()))
	logger.InfoContext(ctx, "order placed", "order", 42)

	// Traces.
	_, span := client.TracerProvider().Tracer("shop").Start(ctx, "import products")
	span.End()
}

func ExampleClient_Recover() {
	client, _ := flare.New(os.Getenv("FLARE_KEY"))
	ctx := context.Background()

	// Report a panic, then let it continue.
	defer client.Recover(ctx)
}

func ExampleContextWithAttributes() {
	client, _ := flare.New(os.Getenv("FLARE_KEY"))

	ctx := flare.ContextWithAttributes(context.Background(), map[string]any{"user.id": "42"})
	client.Report(ctx, errors.New("payment failed"))
}

func Example_http() {
	client, _ := flare.New(os.Getenv("FLARE_KEY"))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(_ http.ResponseWriter, r *http.Request) {
		client.Report(r.Context(), errors.New("user not found"))
	})

	server := &http.Server{Addr: ":8080", Handler: flarehttp.Middleware(client)(mux), ReadHeaderTimeout: 5 * time.Second}
	_ = server
}
