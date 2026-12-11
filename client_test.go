package flare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type received struct {
	header http.Header
	path   string
	body   map[string]any
}

// newTestClient returns a client that sends to a local server, and the
// requests that server received.
func newTestClient(t *testing.T, status int, opts ...Option) (*Client, <-chan received) {
	t.Helper()

	requests := make(chan received, queueSize)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		requests <- received{header: r.Header, path: r.URL.Path, body: body}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)

	client, err := New("test-key", append([]Option{WithEndpoint(server.URL)}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })

	return client, requests
}

func flush(t *testing.T, client *Client) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func next(t *testing.T, requests <-chan received) received {
	t.Helper()

	select {
	case r := <-requests:
		return r
	default:
		t.Fatal("no report was sent")

		return received{}
	}
}

func topFrame(t *testing.T, body map[string]any) map[string]any {
	t.Helper()

	stack, _ := body["stacktrace"].([]any)
	if len(stack) == 0 {
		t.Fatal("report has no stacktrace")
	}

	return stack[0].(map[string]any)
}

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("rejects an invalid endpoint", func(t *testing.T) {
		t.Parallel()

		if _, err := New("key", WithEndpoint("not a url")); err == nil {
			t.Fatal("New returned no error")
		}
	})

	t.Run("an empty key disables the client", func(t *testing.T) {
		t.Parallel()

		client, err := New("")
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		client.Report(context.Background(), errors.New("boom"))
		if err := client.Flush(context.Background()); err != nil {
			t.Fatalf("Flush: %v", err)
		}
		if err := client.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	})
}

func TestClient_Report(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated,
		WithServiceName("shop"), WithServiceVersion("1.2.3"), WithStage("production"))

	ctx := ContextWithAttributes(context.Background(), map[string]any{"user.id": "1", "user.email": "a@example.com"})
	client.Report(ctx, fmt.Errorf("loading user: %w", io.ErrUnexpectedEOF), WithAttribute("user.id", "42"))
	flush(t, client)

	got := next(t, requests)

	if got.path != "/v1/errors" {
		t.Errorf("path = %q, want /v1/errors", got.path)
	}
	for name, want := range map[string]string{
		"x-api-token":  "test-key",
		"Content-Type": "application/json",
		"Accept":       "application/json",
	} {
		if value := got.header.Get(name); value != want {
			t.Errorf("header %s = %q, want %q", name, value, want)
		}
	}

	for key, want := range map[string]any{
		"exceptionClass": "error",
		"message":        "loading user: unexpected EOF",
		"handled":        true,
	} {
		if got.body[key] != want {
			t.Errorf("%s = %v, want %v", key, got.body[key], want)
		}
	}
	if events, ok := got.body["events"].([]any); !ok || len(events) != 0 {
		t.Errorf("events = %v, want an empty array", got.body["events"])
	}
	uuid, _ := got.body["trackingUuid"].(string)
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(uuid) {
		t.Errorf("trackingUuid = %q, want a version 4 UUID", uuid)
	}

	attributes := got.body["attributes"].(map[string]any)
	for key, want := range map[string]any{
		"service.name":           "shop",
		"service.version":        "1.2.3",
		"service.stage":          "production",
		"telemetry.sdk.name":     "spatie/flare-client-go",
		"flare.language.name":    "go",
		"flare.entry_point.type": "cli",
		"user.id":                "42",
		"user.email":             "a@example.com",
	} {
		if attributes[key] != want {
			t.Errorf("attribute %s = %v, want %v", key, attributes[key], want)
		}
	}
	chain := attributes["context.exception"].(map[string]any)["error_chain"].([]any)
	if len(chain) != 2 || chain[0] != "*fmt.wrapError" {
		t.Errorf("error_chain = %v, want the wrapper and the wrapped type", chain)
	}

	frame := topFrame(t, got.body)
	if frame["method"] != "TestClient_Report" {
		t.Errorf("top frame method = %v, want TestClient_Report", frame["method"])
	}
	if frame["class"] != "github.com/spatie/flare-client-go" {
		t.Errorf("top frame class = %v", frame["class"])
	}
	if frame["isApplicationFrame"] != true {
		t.Error("top frame is not an application frame")
	}
	line := fmt.Sprint(frame["lineNumber"])
	snippet, _ := frame["codeSnippet"].(map[string]any)
	if code, _ := snippet[line].(string); !strings.Contains(code, "client.Report(") {
		t.Errorf("code snippet line %s = %q, want the Report call", line, code)
	}
}

func TestClient_Report_options(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated, WithFramework("laravel-go", "0.1.1"))

	stack := "goroutine 7 [running]:\napp/jobs.Send(...)\n\t/src/jobs/send.go:12 +0x1c\n"
	client.Report(context.Background(), errors.New("boom"),
		WithStackTrace([]byte(stack)), WithGrouping(GroupByMessageAndClass))
	flush(t, client)

	got := next(t, requests)
	if got.body["overriddenGrouping"] != "exception_message_and_class" {
		t.Errorf("overriddenGrouping = %v", got.body["overriddenGrouping"])
	}
	frame := topFrame(t, got.body)
	if frame["class"] != "app/jobs" || frame["method"] != "Send" || frame["lineNumber"] != float64(12) {
		t.Errorf("top frame = %v, want the frame from the given stack trace", frame)
	}
	attributes := got.body["attributes"].(map[string]any)
	if attributes["flare.framework.name"] != "laravel-go" || attributes["flare.framework.version"] != "0.1.1" {
		t.Errorf("framework attributes = %v / %v", attributes["flare.framework.name"], attributes["flare.framework.version"])
	}
}

func TestClient_Report_previous(t *testing.T) {
	t.Parallel()

	declined := &declinedError{Code: "insufficient_funds", Err: errors.New("the issuer declined the charge")}

	wrapped := []any{map[string]any{
		"exceptionClass": "error",
		"message":        "the issuer declined the charge",
		"stacktrace":     []any{},
	}}

	tests := []struct {
		name         string
		report       func(*Client)
		wantClass    string
		wantMessage  string
		wantPrevious any
	}{
		{
			name:         "an error that wraps nothing",
			report:       func(c *Client) { c.Report(context.Background(), errors.New("boom")) },
			wantClass:    "error",
			wantMessage:  "boom",
			wantPrevious: nil,
		},
		{
			name: "a wrapped error",
			report: func(c *Client) {
				c.Report(context.Background(), fmt.Errorf("checkout order %d: %w", 12, declined))
			},
			wantClass:    "*flare.declinedError",
			wantMessage:  "checkout order 12: card declined (insufficient_funds): the issuer declined the charge",
			wantPrevious: wrapped,
		},
		{
			name: "a wrapped error with its own class",
			report: func(c *Client) {
				c.Report(context.Background(), fmt.Errorf("checkout order %d: %w", 12, declined), WithClass("PaymentFailed"))
			},
			wantClass:    "PaymentFailed",
			wantMessage:  "checkout order 12: card declined (insufficient_funds): the issuer declined the charge",
			wantPrevious: wrapped,
		},
		{
			name: "a panic with a wrapped error",
			report: func(c *Client) {
				func() {
					defer func() { c.ReportPanic(context.Background(), recover()) }()
					panic(fmt.Errorf("checkout order %d: %w", 12, declined))
				}()
			},
			wantClass:    "*flare.declinedError",
			wantMessage:  "checkout order 12: card declined (insufficient_funds): the issuer declined the charge",
			wantPrevious: wrapped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, requests := newTestClient(t, http.StatusCreated)

			tt.report(client)
			flush(t, client)

			got := next(t, requests)
			if got.body["exceptionClass"] != tt.wantClass {
				t.Errorf("exceptionClass = %v, want %v", got.body["exceptionClass"], tt.wantClass)
			}
			if got.body["message"] != tt.wantMessage {
				t.Errorf("message = %v, want %v", got.body["message"], tt.wantMessage)
			}
			// A missing key reads as nil.
			if previous := got.body["previous"]; !reflect.DeepEqual(previous, tt.wantPrevious) {
				t.Errorf("previous = %v, want %v", previous, tt.wantPrevious)
			}
		})
	}
}

func TestClient_Report_ignoresNil(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	client.Report(context.Background(), nil)
	flush(t, client)

	if len(requests) != 0 {
		t.Fatal("a nil error was reported")
	}
}

func TestClient_Report_callsErrorHandlerOnFailure(t *testing.T) {
	t.Parallel()

	failures := make(chan error, 1)
	client, _ := newTestClient(t, http.StatusForbidden, WithErrorHandler(func(err error) { failures <- err }))

	client.Report(context.Background(), errors.New("boom"))
	flush(t, client)

	select {
	case err := <-failures:
		if !strings.Contains(err.Error(), "403") {
			t.Errorf("error = %v, want it to name the status", err)
		}
	default:
		t.Fatal("the error handler was not called")
	}
}

func explode(value *int) int {
	return *value
}

func brew() {
	panic("out of coffee")
}

func TestClient_ReportPanic(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		panics      func()
		wantClass   string
		wantMessage string
		wantMethod  string
	}{
		{
			name:        "runtime error",
			panics:      func() { explode(nil) },
			wantClass:   "runtime.errorString",
			wantMessage: "runtime error: invalid memory address or nil pointer dereference",
			wantMethod:  "explode",
		},
		{
			name:        "plain value",
			panics:      brew,
			wantClass:   "panic",
			wantMessage: "out of coffee",
			wantMethod:  "brew",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, requests := newTestClient(t, http.StatusCreated)

			func() {
				defer func() { client.ReportPanic(context.Background(), recover()) }()
				tt.panics()
			}()
			flush(t, client)

			got := next(t, requests)
			if got.body["exceptionClass"] != tt.wantClass {
				t.Errorf("exceptionClass = %v, want %v", got.body["exceptionClass"], tt.wantClass)
			}
			if got.body["message"] != tt.wantMessage {
				t.Errorf("message = %v, want %v", got.body["message"], tt.wantMessage)
			}
			if got.body["handled"] != false {
				t.Error("a panic was reported as handled")
			}
			if method := topFrame(t, got.body)["method"]; method != tt.wantMethod {
				t.Errorf("top frame method = %v, want %v", method, tt.wantMethod)
			}
		})
	}
}

func TestClient_Recover(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	var repanicked any
	func() {
		defer func() { repanicked = recover() }()
		defer client.Recover(context.Background())
		panic("out of coffee")
	}()

	if repanicked != "out of coffee" {
		t.Errorf("Recover panicked again with %v, want the original value", repanicked)
	}
	if got := next(t, requests); got.body["message"] != "out of coffee" {
		t.Errorf("message = %v", got.body["message"])
	}
}

func TestClient_Flush_stopsWhenContextIsDone(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	client, err := New("test-key", WithEndpoint(server.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	client.Report(context.Background(), errors.New("boom"))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := client.Flush(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Flush = %v, want a deadline error", err)
	}
	if err := client.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown = %v, want a deadline error", err)
	}
}

func TestClient_Shutdown(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	client.Report(context.Background(), errors.New("before"))
	if err := client.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := next(t, requests); got.body["message"] != "before" {
		t.Errorf("message = %v, want the report queued before Shutdown", got.body["message"])
	}

	client.Report(context.Background(), errors.New("after"))
	if err := client.Flush(context.Background()); err != nil {
		t.Fatalf("Flush after Shutdown: %v", err)
	}
	if err := client.Shutdown(context.Background()); err != nil {
		t.Fatalf("second Shutdown: %v", err)
	}
	if len(requests) != 0 {
		t.Fatal("a report was sent after Shutdown")
	}
}

func TestNew_rejectsBadOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opt  Option
	}{
		{"nil http client", WithHTTPClient(nil)},
		{"nil error handler", WithErrorHandler(nil)},
		{"nil log level", WithLogLevel(nil)},
		{"sample rate that is not a number", WithTraceSampleRate(math.NaN())},
		{"sample rate above 1", WithTraceSampleRate(1.5)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := New("key", tt.opt); err == nil {
				t.Fatal("New returned no error")
			}
		})
	}
}

type panickingJSON struct{}

func (panickingJSON) MarshalJSON() ([]byte, error) { panic("cannot encode") }

func TestClient_Report_keepsReportsWithBadAttributes(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	client.Report(context.Background(), errors.New("boom"),
		WithAttribute("order", 42),
		WithAttribute("ratio", math.NaN()),
		WithAttribute("callback", func() {}),
		WithAttribute("broken", panickingJSON{}),
		WithAttribute("long", strings.Repeat("a", 5*maxAttributeSize)),
	)
	flush(t, client)

	attrs, _ := next(t, requests).body["attributes"].(map[string]any)
	if attrs["order"] != float64(42) {
		t.Errorf("order = %v, want 42", attrs["order"])
	}
	if attrs["ratio"] != "NaN" {
		t.Errorf("ratio = %v, want the text NaN", attrs["ratio"])
	}
	if attrs["broken"] != "flare.panickingJSON" {
		t.Errorf("broken = %v, want the type name", attrs["broken"])
	}
	if _, isText := attrs["callback"].(string); !isText {
		t.Errorf("callback = %v, want text", attrs["callback"])
	}
	if long, _ := attrs["long"].(string); len(long) == 0 || len(long) > maxAttributeSize+len("…") {
		t.Errorf("long attribute has %d bytes, want it cut to %d", len(long), maxAttributeSize)
	}
}

// Run with -race: the worker must not read a value the caller still owns.
func TestClient_Report_copiesAttributes(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	cart := map[string]any{"items": 1}
	client.Report(context.Background(), errors.New("boom"), WithAttribute("cart", cart))
	for i := range 1000 {
		cart[strconv.Itoa(i)] = i
	}
	flush(t, client)

	attrs, _ := next(t, requests).body["attributes"].(map[string]any)
	if sent, _ := attrs["cart"].(map[string]any); len(sent) != 1 {
		t.Errorf("cart = %v, want it as it was when reported", attrs["cart"])
	}
}

func TestClient_Report_limitsSize(t *testing.T) {
	t.Parallel()

	t.Run("cuts a long message", func(t *testing.T) {
		t.Parallel()

		client, requests := newTestClient(t, http.StatusCreated)

		client.Report(context.Background(), errors.New(strings.Repeat("a", 600_000)))
		flush(t, client)

		message, _ := next(t, requests).body["message"].(string)
		if len(message) == 0 || len(message) > maxMessageSize+len("…") {
			t.Errorf("message has %d bytes, want it cut to %d", len(message), maxMessageSize)
		}
	})

	t.Run("does not send a report that Flare would reject", func(t *testing.T) {
		t.Parallel()

		failures := make(chan error, 1)
		client, requests := newTestClient(t, http.StatusCreated, WithErrorHandler(func(err error) { failures <- err }))

		var opts []ReportOption
		for i := range 40 {
			opts = append(opts, WithAttribute(strconv.Itoa(i), strings.Repeat("a", maxAttributeSize)))
		}
		client.Report(context.Background(), errors.New("boom"), opts...)
		flush(t, client)

		if len(requests) != 0 {
			t.Fatal("the report was sent")
		}
		select {
		case err := <-failures:
			if !strings.Contains(err.Error(), "too large") {
				t.Errorf("error = %v", err)
			}
		default:
			t.Fatal("the error handler was not called")
		}
	})
}

type missingError struct{ reason string }

func (e *missingError) Error() string { return e.reason }

func TestClient_Report_survivesATypedNilError(t *testing.T) {
	t.Parallel()

	failures := make(chan error, 1)
	client, _ := newTestClient(t, http.StatusCreated, WithErrorHandler(func(err error) { failures <- err }))

	var err *missingError
	client.Report(context.Background(), err)

	select {
	case failure := <-failures:
		if !strings.Contains(failure.Error(), "panic while reporting") {
			t.Errorf("error = %v", failure)
		}
	default:
		t.Fatal("the error handler was not called")
	}
}

func TestClient_survivesAPanickingErrorHandler(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusForbidden, WithErrorHandler(func(error) { panic("handler failed") }))

	client.Report(context.Background(), errors.New("first"))
	flush(t, client)
	client.Report(context.Background(), errors.New("second"))
	flush(t, client)

	if len(requests) != 2 {
		t.Fatalf("got %d requests, want the worker to keep sending after the panic", len(requests))
	}
}

func TestClient_doesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	redirecting := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	t.Cleanup(redirecting.Close)

	failures := make(chan error, 1)
	client, err := New("test-key", WithEndpoint(redirecting.URL), WithErrorHandler(func(err error) { failures <- err }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })

	client.Report(context.Background(), errors.New("boom"))
	flush(t, client)

	if hits.Load() != 0 {
		t.Fatal("the API key and the report were sent to another host")
	}
	select {
	case failure := <-failures:
		if !strings.Contains(failure.Error(), "307") {
			t.Errorf("error = %v, want it to name the status", failure)
		}
	default:
		t.Fatal("the error handler was not called")
	}
}

func TestClient_Recover_keepsThePanicWithoutAContext(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	var repanicked any
	func() {
		var ctx context.Context
		defer func() { repanicked = recover() }()
		defer client.Recover(ctx)
		panic("out of coffee")
	}()

	if repanicked != "out of coffee" {
		t.Errorf("Recover panicked again with %v, want the original value", repanicked)
	}
	if got := next(t, requests); got.body["message"] != "out of coffee" {
		t.Errorf("message = %v", got.body["message"])
	}
}

func TestClient_Shutdown_keepsItsDeadlineWhileFlushWaits(t *testing.T) {
	t.Parallel()

	// A Flare that never answers, so the worker is stuck and the queue fills.
	busy, release := make(chan struct{}, queueSize), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		busy <- struct{}{}
		<-release
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	client, err := New("test-key", WithEndpoint(server.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	client.Report(context.Background(), errors.New("boom"))
	<-busy
	for range queueSize {
		client.Report(context.Background(), errors.New("boom"))
	}

	flushCtx, stopFlush := context.WithCancel(context.Background())
	t.Cleanup(stopFlush)
	go func() { _ = client.Flush(flushCtx) }()
	time.Sleep(50 * time.Millisecond)

	started := time.Now()
	client.Report(context.Background(), errors.New("boom"))

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := client.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown = %v, want a deadline error", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("Report and Shutdown took %v with a 100ms deadline", elapsed)
	}
}

func TestClient_Report_tellsFailuresApart(t *testing.T) {
	t.Parallel()

	t.Run("a refused report", func(t *testing.T) {
		t.Parallel()

		failures := make(chan error, 1)
		client, _ := newTestClient(t, http.StatusForbidden, WithErrorHandler(func(err error) { failures <- err }))

		client.Report(context.Background(), errors.New("boom"))
		flush(t, client)

		var refused *HTTPError
		if err := <-failures; !errors.As(err, &refused) || refused.StatusCode != http.StatusForbidden || refused.Path != "/v1/errors" {
			t.Errorf("error = %v, want an HTTPError for a 403 on /v1/errors", err)
		}
	})

	t.Run("a full queue", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
		t.Cleanup(server.Close)
		t.Cleanup(func() { close(release) })

		var full atomic.Int32
		client, err := New("test-key", WithEndpoint(server.URL), WithErrorHandler(func(err error) {
			if errors.Is(err, ErrQueueFull) {
				full.Add(1)
			}
		}))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			_ = client.Shutdown(ctx)
		})

		for range 2 * queueSize {
			client.Report(context.Background(), errors.New("boom"))
		}

		if full.Load() == 0 {
			t.Fatal("the error handler never got ErrQueueFull")
		}
	})
}

func TestClient_Report_withClass(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated)

	client.Report(context.Background(), errors.New("card declined"), WithClass("PaymentFailed"))
	flush(t, client)

	if got := next(t, requests).body["exceptionClass"]; got != "PaymentFailed" {
		t.Errorf("exceptionClass = %v, want PaymentFailed", got)
	}
}

func TestClient_Report_withContextAttributes(t *testing.T) {
	t.Parallel()

	type tenant struct{}
	failed := make(chan error, 1)
	client, requests := newTestClient(t, http.StatusCreated,
		WithContextAttributes(func(ctx context.Context) map[string]any {
			return map[string]any{"tenant": ctx.Value(tenant{}), "user.id": "from the resolver"}
		}),
		WithContextAttributes(func(context.Context) map[string]any { panic("broken resolver") }),
		WithErrorHandler(func(err error) { failed <- err }),
	)

	ctx := context.WithValue(context.Background(), tenant{}, "acme")
	ctx = ContextWithAttributes(ctx, map[string]any{"user.id": "from the context"})
	client.Report(ctx, errors.New("card declined"))
	flush(t, client)

	attributes := next(t, requests).body["attributes"].(map[string]any)
	if got := attributes["tenant"]; got != "acme" {
		t.Errorf("tenant = %v, want acme", got)
	}
	if got := attributes["user.id"]; got != "from the context" {
		t.Errorf("user.id = %v, want the value of the context", got)
	}
	if err := <-failed; !strings.Contains(err.Error(), "broken resolver") {
		t.Errorf("error handler got %v, want the panic of the resolver", err)
	}
}

func TestClient_Report_withContext(t *testing.T) {
	t.Parallel()

	client, requests := newTestClient(t, http.StatusCreated,
		WithGlobalContext("shop", map[string]any{"region": "eu"}),
		WithGlobalContext("payment", map[string]any{"provider": "from the client"}),
	)

	ctx := AttachContext(context.Background(), "order", map[string]any{"id": 42})
	ctx = AttachContext(ctx, "payment", map[string]any{"provider": "from the context"})
	client.Report(ctx, errors.New("card declined"), WithContext("payment", map[string]any{"provider": "mollie"}))
	flush(t, client)

	attributes := next(t, requests).body["attributes"].(map[string]any)
	want := map[string]any{
		"shop":    map[string]any{"region": "eu"},
		"order":   map[string]any{"id": float64(42)},
		"payment": map[string]any{"provider": "mollie"},
	}
	if got := attributes["context.custom"]; !reflect.DeepEqual(got, want) {
		t.Errorf("context.custom = %v, want %v", got, want)
	}
}

func TestResourceAttributes_languageVersion(t *testing.T) {
	t.Parallel()

	attrs := resourceAttributes(defaultConfig("test-key"))
	if got := attrs["process.runtime.version"]; got != runtime.Version() {
		t.Errorf("process.runtime.version = %v, want %v", got, runtime.Version())
	}
	if got, _ := attrs["flare.language.version"].(string); got == "" || strings.HasPrefix(got, "go") {
		t.Errorf("flare.language.version = %q, want the version without the go prefix", got)
	}
}

func TestClient_SendTestReport(t *testing.T) {
	t.Parallel()

	t.Run("sends a test error and waits for it", func(t *testing.T) {
		t.Parallel()

		client, requests := newTestClient(t, http.StatusCreated, WithGlobalContext("shop", map[string]any{"id": 7}))
		if err := client.SendTestReport(t.Context(), WithAttribute("process.command", "flare:test")); err != nil {
			t.Fatalf("SendTestReport: %v", err)
		}

		body := next(t, requests).body
		if body["exceptionClass"] != "FlareTestError" || body["handled"] != true {
			t.Errorf("class = %v / handled %v, want a handled FlareTestError", body["exceptionClass"], body["handled"])
		}
		if body["message"] != "This is an error to test if the integration with Flare works." {
			t.Errorf("message = %v", body["message"])
		}
		if method := topFrame(t, body)["method"]; method != "TestClient_SendTestReport.func1" {
			t.Errorf("top frame = %v, want the caller of SendTestReport", method)
		}
		attrs := body["attributes"].(map[string]any)
		if attrs["context.custom"] == nil {
			t.Error("context.custom is missing, want the context of every report")
		}
		if attrs["process.command"] != "flare:test" {
			t.Errorf("process.command = %v, want the attribute of the report option", attrs["process.command"])
		}
	})

	t.Run("returns why Flare refused it", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t, http.StatusUnauthorized)

		var refused *HTTPError
		if err := client.SendTestReport(t.Context()); !errors.As(err, &refused) || refused.StatusCode != http.StatusUnauthorized {
			t.Errorf("error = %v, want an HTTPError for a 401", err)
		}
	})

	t.Run("fails without a key", func(t *testing.T) {
		t.Parallel()

		client, err := New("")
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if err := client.SendTestReport(t.Context()); !errors.Is(err, ErrNoKey) {
			t.Errorf("error = %v, want ErrNoKey", err)
		}
	})
}
