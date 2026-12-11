package flaregin_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flaregin"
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

// serve runs one request through a Gin engine with the middleware and
// returns the response.
func serve(client *flare.Client, method, route string, handler gin.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	router := gin.New()
	router.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) {
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	router.Use(flaregin.Middleware(client))
	router.Handle(method, route, handler)

	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	return res
}

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	m.Run()
}

func TestMiddleware_tracesRequests(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/users/7?tab=orders&token=abc", nil)
	req.Header.Set("User-Agent", "test-agent")
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	res := serve(client, http.MethodGet, "/users/:id", func(c *gin.Context) {
		c.Status(http.StatusTeapot)
	}, req)

	if res.Code != http.StatusTeapot {
		t.Fatalf("status = %d, want the handler's status", res.Code)
	}

	got, attrs := span(t, find(t, flush(), "/v1/traces"))

	for key, want := range map[string]any{
		"name":         "GET /users/:id",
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
		"flare.entry_point.value":              "http://shop.test/users/7?tab=orders&token=REDACTED",
		"flare.entry_point.handler.identifier": "GET /users/:id",
		"http.request.method":                  "GET",
		"http.route":                           "/users/:id",
		"http.response.status_code":            "418",
		"url.full":                             "http://shop.test/users/7?tab=orders&token=REDACTED",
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

func TestMiddleware_tracesUnknownRoutes(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	res := serve(client, http.MethodGet, "/health", func(*gin.Context) {},
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/nothing-here", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.Code)
	}

	got, attrs := span(t, find(t, flush(), "/v1/traces"))
	if got["name"] != "GET" {
		t.Errorf("span name = %v, want the method only", got["name"])
	}
	if attrs["http.response.status_code"] != "404" {
		t.Errorf("status code = %v, want 404", attrs["http.response.status_code"])
	}
	if route, found := attrs["http.route"]; found {
		t.Errorf("http.route = %v, want none", route)
	}
}

func TestMiddleware_marksServerErrors(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	serve(client, http.MethodGet, "/health", func(c *gin.Context) {
		c.String(http.StatusServiceUnavailable, "down")
	}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health", nil))

	got, _ := span(t, find(t, flush(), "/v1/traces"))
	if code := got["status"].(map[string]any)["code"]; code != float64(2) {
		t.Errorf("span status code = %v, want 2 (error)", code)
	}
}

func TestMiddleware_linksReportedErrorsToTheRequest(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	serve(client, http.MethodPost, "/orders", func(c *gin.Context) {
		client.Report(c.Request.Context(), errors.New("payment failed"))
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
	for _, key := range []string{"traceId", "spanId"} {
		if report[key] != got[key] {
			t.Errorf("report %s = %v, want the request span's %v", key, report[key], got[key])
		}
	}
}

func boom(*gin.Context) {
	panic("out of coffee")
}

func TestMiddleware_reportsPanics(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	res := serve(client, http.MethodGet, "/coffee", boom, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/coffee", nil))
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want the 500 of Gin's recovery", res.Code)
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
	if report["spanId"] != got["spanId"] {
		t.Errorf("report spanId = %v, want the request span %v", report["spanId"], got["spanId"])
	}
	if attrs["http.response.status_code"] != "500" {
		t.Errorf("status code = %v, want 500", attrs["http.response.status_code"])
	}
	if code := got["status"].(map[string]any)["code"]; code != float64(2) {
		t.Errorf("span status code = %v, want 2 (error)", code)
	}
}

func TestMiddleware_passesPanicsOn(t *testing.T) {
	t.Parallel()

	client, _ := newClient(t)

	router := gin.New()
	router.Use(flaregin.Middleware(client))
	router.GET("/coffee", boom)

	defer func() {
		if recovered := recover(); recovered != "out of coffee" {
			t.Errorf("got panic %v, want the handler's panic", recovered)
		}
	}()
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/coffee", nil))
}

func TestMiddleware_ignoresAbortedHandlers(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t)

	router := gin.New()
	router.Use(flaregin.Middleware(client))
	router.GET("/stream", func(*gin.Context) { panic(http.ErrAbortHandler) })

	func() {
		defer func() { _ = recover() }()
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/stream", nil))
	}()

	for _, s := range flush() {
		if s.path == "/v1/errors" {
			t.Fatal("an aborted handler was reported as an error")
		}
	}
}

func TestMiddleware_censorsClientIPs(t *testing.T) {
	t.Parallel()

	client, flush := newClient(t, flare.WithCensoredClientIPs())

	serve(client, http.MethodGet, "/files", func(*gin.Context) {},
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://shop.test/files", nil))

	_, attrs := span(t, find(t, flush(), "/v1/traces"))
	if address, found := attrs["client.address"]; found {
		t.Errorf("client.address = %v, want it left out", address)
	}
}
