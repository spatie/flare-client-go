package flarehttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarehttp"
)

type sent struct {
	path string
	body map[string]any
}

// newClient returns a client that sends to a local stand-in for Flare, and
// a function that flushes the client and returns what that server received.
func newClient(t *testing.T, opts ...flare.Option) (*flare.Client, func() []sent) {
	t.Helper()

	requests := make(chan sent, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		requests <- sent{r.URL.Path, body}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)

	client, err := flare.New("test-key", append([]flare.Option{flare.WithEndpoint(server.URL), flare.WithTraceSampleRate(1)}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })

	return client, func() []sent {
		t.Helper()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Flush(ctx); err != nil {
			t.Fatalf("Flush: %v", err)
		}

		var all []sent
		for {
			select {
			case s := <-requests:
				all = append(all, s)
			default:
				return all
			}
		}
	}
}

func find(t *testing.T, all []sent, path string) map[string]any {
	t.Helper()

	for _, s := range all {
		if s.path == path {
			return s.body
		}
	}
	t.Fatalf("nothing was sent to %s", path)

	return nil
}

// span returns the first span of a traces request, with its attributes as a
// map of their typed values.
func span(t *testing.T, traces map[string]any) (map[string]any, map[string]any) {
	t.Helper()

	resourceSpans := traces["resourceSpans"].([]any)[0].(map[string]any)
	scopeSpans := resourceSpans["scopeSpans"].([]any)[0].(map[string]any)
	first := scopeSpans["spans"].([]any)[0].(map[string]any)

	attrs := map[string]any{}
	list, _ := first["attributes"].([]any)
	for _, item := range list {
		kv := item.(map[string]any)
		for _, value := range kv["value"].(map[string]any) {
			attrs[kv["key"].(string)] = value
		}
	}

	return first, attrs
}

// serve runs one request through the middleware and returns the response
// and the value the handler panicked with, if any.
func serve(client *flare.Client, pattern string, handler http.HandlerFunc, req *http.Request) (res *httptest.ResponseRecorder, panicked any) {
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, handler)

	res = httptest.NewRecorder()
	defer func() { panicked = recover() }()
	flarehttp.Middleware(client)(mux).ServeHTTP(res, req)

	return res, nil
}

func TestMiddleware_tracesRequests(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/users/7?tab=orders", nil)
	req.Header.Set("User-Agent", "test-agent")
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	res, _ := serve(client, "GET /users/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}, req)

	if res.Code != http.StatusTeapot {
		t.Fatalf("status = %d, want the handler's status", res.Code)
	}

	got, attrs := span(t, find(t, flush(), "/v1/traces"))

	for key, want := range map[string]any{
		"name":         "GET /users/{id}",
		"kind":         float64(2),
		"traceId":      "4bf92f3577b34da6a3ce929d0e0e4736",
		"parentSpanId": "00f067aa0ba902b7",
	} {
		if got[key] != want {
			t.Errorf("span %s = %v, want %v", key, got[key], want)
		}
	}
	for key, want := range map[string]any{
		"flare.span_type":                      "request",
		"flare.entry_point.type":               "web",
		"flare.entry_point.value":              "http://shop.test/users/7?tab=orders",
		"flare.entry_point.handler.identifier": "GET /users/{id}",
		"http.request.method":                  "GET",
		"http.route":                           "/users/{id}",
		"http.response.status_code":            "418",
		"url.full":                             "http://shop.test/users/7?tab=orders",
		"url.path":                             "/users/7",
		"server.address":                       "shop.test",
		"user_agent.original":                  "test-agent",
		"client.address":                       "192.0.2.1",
	} {
		if attrs[key] != want {
			t.Errorf("attribute %s = %v, want %v", key, attrs[key], want)
		}
	}
}

func TestMiddleware_marksServerErrors(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	serve(client, "/health", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health", nil))

	got, _ := span(t, find(t, flush(), "/v1/traces"))
	if code := got["status"].(map[string]any)["code"]; code != float64(2) {
		t.Errorf("span status code = %v, want 2 (error)", code)
	}
	if got["name"] != "GET /health" {
		t.Errorf("span name = %v, want GET /health", got["name"])
	}
}

func TestMiddleware_linksReportedErrorsToTheRequest(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	serve(client, "POST /orders", func(_ http.ResponseWriter, r *http.Request) {
		client.Report(r.Context(), errors.New("payment failed"))
	}, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://shop.test/orders", nil))

	all := flush()
	report := find(t, all, "/v1/errors")
	attrs := report["attributes"].(map[string]any)
	for key, want := range map[string]any{
		"flare.entry_point.type":               "web",
		"flare.entry_point.value":              "http://shop.test/orders",
		"flare.entry_point.handler.identifier": "POST /orders",
		"http.route":                           "/orders",
		"http.request.method":                  "POST",
	} {
		if attrs[key] != want {
			t.Errorf("report attribute %s = %v, want %v", key, attrs[key], want)
		}
	}

	got, _ := span(t, find(t, all, "/v1/traces"))
	event := got["events"].([]any)[0].(map[string]any)
	if event["name"] != "exception" {
		t.Errorf("span event = %v, want the reported error", event["name"])
	}
	for _, key := range []string{"traceId", "spanId"} {
		if report[key] != got[key] {
			t.Errorf("report %s = %v, want the request span's %v", key, report[key], got[key])
		}
	}
	if report["traceSampled"] != true {
		t.Errorf("traceSampled = %v, want true", report["traceSampled"])
	}
}

func TestMiddleware_reportsUnsampledTraces(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t, flare.WithTraceSampleRate(0))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://shop.test/orders", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	serve(client, "POST /orders", func(_ http.ResponseWriter, r *http.Request) {
		client.Report(r.Context(), errors.New("payment failed"))
	}, req)

	report := find(t, flush(), "/v1/errors")
	if report["traceId"] != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("traceId = %v, want the trace of the traceparent header", report["traceId"])
	}
	if report["traceSampled"] != false {
		t.Errorf("traceSampled = %v, want false: the client sends no spans for this trace", report["traceSampled"])
	}
}

func boom(http.ResponseWriter, *http.Request) {
	panic("out of coffee")
}

func TestMiddleware_reportsPanics(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	_, panicked := serve(client, "GET /coffee", boom, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/coffee", nil))
	if panicked != "out of coffee" {
		t.Fatalf("the middleware swallowed the panic: got %v", panicked)
	}

	all := flush()
	report := find(t, all, "/v1/errors")
	if report["message"] != "out of coffee" || report["handled"] != false {
		t.Errorf("report = %v / handled %v, want the unhandled panic", report["message"], report["handled"])
	}
	if method := report["stacktrace"].([]any)[0].(map[string]any)["method"]; method != "boom" {
		t.Errorf("top frame = %v, want the handler that panicked", method)
	}
	if route := report["attributes"].(map[string]any)["http.route"]; route != "/coffee" {
		t.Errorf("http.route = %v, want /coffee", route)
	}

	got, attrs := span(t, find(t, all, "/v1/traces"))
	if report["spanId"] != got["spanId"] || report["traceSampled"] != true {
		t.Errorf("report spanId = %v / traceSampled %v, want the request span %v, sampled",
			report["spanId"], report["traceSampled"], got["spanId"])
	}
	if attrs["http.response.status_code"] != "500" {
		t.Errorf("status code = %v, want 500", attrs["http.response.status_code"])
	}
	if code := got["status"].(map[string]any)["code"]; code != float64(2) {
		t.Errorf("span status code = %v, want 2 (error)", code)
	}
}

func TestMiddleware_ignoresAbortedHandlers(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	_, panicked := serve(client, "/stream", func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/stream", nil))
	if panicked != http.ErrAbortHandler { //nolint:errorlint // the exact panic value must come back
		t.Fatalf("got panic %v, want http.ErrAbortHandler", panicked)
	}

	for _, s := range flush() {
		if s.path == "/v1/errors" {
			t.Fatal("an aborted handler was reported as an error")
		}
	}
}

func TestMiddleware_keepsStreamingWorking(t *testing.T) {
	t.Parallel()

	client, _ := newClient(t)

	res, _ := serve(client, "/events", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "data: hi\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through ResponseController: %v", err)
		}
		if _, ok := w.(http.Flusher); !ok {
			t.Error("the writer is not an http.Flusher")
		}
	}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil))

	if !res.Flushed {
		t.Error("the response was not flushed")
	}
}

func TestMiddleware_recordsTheStatusTheClientGets(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/", nil)
	serve(client, "/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusOK)
		w.WriteHeader(http.StatusInternalServerError)
	}, req)

	_, attrs := span(t, find(t, flush(), "/v1/traces"))
	if attrs["http.response.status_code"] != "200" {
		t.Errorf("status code = %v, want 200", attrs["http.response.status_code"])
	}
}

func TestMiddleware_keepsHijackingWorking(t *testing.T) {
	t.Parallel()

	client, _ := newClient(t)

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "the writer is no http.Hijacker", http.StatusInternalServerError)

			return
		}
		conn, buf, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 8\r\nConnection: close\r\n\r\nhijacked")
		_ = buf.Flush()
	})
	server := httptest.NewServer(flarehttp.Middleware(client)(handler))
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	if body, _ := io.ReadAll(res.Body); string(body) != "hijacked" {
		t.Errorf("body = %q, want the hijacked response", body)
	}
}

func TestMiddleware_privacy(t *testing.T) {
	t.Parallel()

	request := func(t *testing.T, opts ...flare.Option) map[string]any {
		t.Helper()

		client, flush := newClient(t, opts...)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/files?Signature=abc&page=2", nil)
		serve(client, "/files", func(http.ResponseWriter, *http.Request) {}, req)
		_, attrs := span(t, find(t, flush(), "/v1/traces"))

		return attrs
	}

	t.Run("redacts signed URL parameters", func(t *testing.T) {
		t.Parallel()

		attrs := request(t)
		if want := "http://shop.test/files?Signature=REDACTED&page=2"; attrs["url.full"] != want {
			t.Errorf("url.full = %v, want %v", attrs["url.full"], want)
		}
		if attrs["client.address"] == nil {
			t.Error("client.address is missing, want it sent by default")
		}
	})

	t.Run("redacts sensitive query parameters", func(t *testing.T) {
		t.Parallel()

		client, flush := newClient(t)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/files?token=abc&page=2", nil)
		serve(client, "/files", func(_ http.ResponseWriter, r *http.Request) {
			client.Report(r.Context(), errors.New("boom"))
		}, req)
		requests := flush()

		want := "http://shop.test/files?token=REDACTED&page=2"
		_, attrs := span(t, find(t, requests, "/v1/traces"))
		for _, key := range []string{"url.full", "flare.entry_point.value"} {
			if attrs[key] != want {
				t.Errorf("span %s = %v, want %v", key, attrs[key], want)
			}
		}
		report := find(t, requests, "/v1/errors")["attributes"].(map[string]any)
		for _, key := range []string{"url.full", "flare.entry_point.value"} {
			if report[key] != want {
				t.Errorf("report %s = %v, want %v", key, report[key], want)
			}
		}
	})

	t.Run("can add sensitive query parameters", func(t *testing.T) {
		t.Parallel()

		attrs := request(t, flare.WithCensoredQueryParameters("page"))
		if want := "http://shop.test/files?Signature=REDACTED&page=REDACTED"; attrs["url.full"] != want {
			t.Errorf("url.full = %v, want %v", attrs["url.full"], want)
		}
	})

	t.Run("can leave out the client IP", func(t *testing.T) {
		t.Parallel()

		if attrs := request(t, flare.WithCensoredClientIPs()); attrs["client.address"] != nil {
			t.Errorf("client.address = %v, want none", attrs["client.address"])
		}
	})
}
