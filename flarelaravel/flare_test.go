package flarelaravel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	flare "github.com/spatie/flare-client-go"
)

type sent struct {
	path string
	body map[string]any
}

type failingJob struct{}

func (failingJob) Handle(ctx context.Context) error {
	laravel.Report(ctx, errors.New("mail server is down"))

	return nil
}

type failingCommand struct{}

func (failingCommand) Name() string { return "import" }

func (failingCommand) Description() string { return "Fails." }

func (failingCommand) Run(context.Context, *console.Console) error {
	return errors.New("import failed")
}

func brew(*web.Request) *web.Response {
	panic("out of coffee")
}

func routes(route *routing.Router, _ *config.Config) {
	route.Get("/users/{user}", func(*web.Request) *web.Response {
		return web.Text("ok")
	})
	route.Get("/fail", func(*web.Request) *web.Response {
		return web.Fail(errors.New("database is down"))
	})
	route.Get("/panic", brew)
}

// newApp starts a Laravel application with Flare installed, sending to a
// local stand-in for Flare. The returned function flushes the client and
// returns what that server received.
func newApp(t *testing.T, key string, opts ...flare.Option) (*laraveltest.Client, func() []sent) {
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

	pkg := New(append([]flare.Option{flare.WithTraceSampleRate(1)}, opts...)...)
	app := laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{Web: routes},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(auth.Session[customer]{})
		},
		Jobs:           []any{failingJob{}},
		Commands:       []laravel.Command{failingCommand{}},
		Packages:       []laravel.Package{pkg},
		TracerProvider: pkg.TracerProvider(),
	}, laraveltest.Env(map[string]string{"FLARE_KEY": key, "FLARE_URL": server.URL, "APP_NAME": "shop"}))

	return app, func() []sent {
		t.Helper()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := pkg.started().Flush(ctx); err != nil {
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

// typed turns an OTLP attribute list into a map of its typed values.
func typed(list any) map[string]any {
	out := map[string]any{}
	items, _ := list.([]any)
	for _, item := range items {
		kv := item.(map[string]any)
		for _, value := range kv["value"].(map[string]any) {
			out[kv["key"].(string)] = value
		}
	}

	return out
}

// spans returns every span in the traces requests, by name.
func spans(all []sent) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, s := range all {
		if s.path != "/v1/traces" {
			continue
		}
		for _, resource := range s.body["resourceSpans"].([]any) {
			for _, scope := range resource.(map[string]any)["scopeSpans"].([]any) {
				for _, span := range scope.(map[string]any)["spans"].([]any) {
					span := span.(map[string]any)
					out[span["name"].(string)] = span
				}
			}
		}
	}

	return out
}

func wantAttributes(t *testing.T, got, want map[string]any) {
	t.Helper()

	for key, value := range want {
		if got[key] != value {
			t.Errorf("attribute %s = %v, want %v", key, got[key], value)
		}
	}
}

func TestPackage_tracesRequests(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Get("/users/7?tab=orders").AssertOK()

	span, ok := spans(flush())["GET /users/{user}"]
	if !ok {
		t.Fatal("no request span was sent")
	}
	wantAttributes(t, typed(span["attributes"]), map[string]any{
		"flare.span_type":                      "request",
		"flare.entry_point.type":               "web",
		"flare.entry_point.handler.identifier": "GET /users/{user}",
		"http.route":                           "/users/{user}",
		"url.path":                             "/users/7",
	})
}

func TestPackage_redactsSensitiveQueryParameters(t *testing.T) {
	app, flush := newApp(t, "test-key", flare.WithCensoredQueryParameters("pin"))

	app.Get("/fail?token=secret-token&pin=1234&page=2").AssertStatus(http.StatusInternalServerError)
	all := flush()

	attributes := map[string]map[string]any{
		"span":   typed(spans(all)["GET /fail"]["attributes"]),
		"report": find(t, all, "/v1/errors")["attributes"].(map[string]any),
	}
	for name, attrs := range attributes {
		for _, key := range []string{"url.full", "flare.entry_point.value"} {
			value, _ := attrs[key].(string)
			if !strings.HasSuffix(value, "/fail?token=REDACTED&pin=REDACTED&page=2") {
				t.Errorf("%s %s = %q, want the token and the pin redacted", name, key, value)
			}
		}
	}
}

func TestPackage_sendsLogs(t *testing.T) {
	app, flush := newApp(t, "test-key")

	// Laravel logs a failed request with the application's logger.
	app.Get("/fail").AssertStatus(http.StatusInternalServerError)
	all := flush()

	resource := find(t, all, "/v1/logs")["resourceLogs"].([]any)[0].(map[string]any)
	wantAttributes(t, typed(resource["resource"].(map[string]any)["attributes"]), map[string]any{
		"service.name":         "shop",
		"service.stage":        "testing",
		"flare.framework.name": "laravel-go",
	})

	// Laravel's own package logged the record, so that is its scope.
	var record map[string]any
	for _, scope := range resource["scopeLogs"].([]any) {
		for _, r := range scope.(map[string]any)["logRecords"].([]any) {
			if r.(map[string]any)["body"].(map[string]any)["stringValue"] != "database is down" {
				continue
			}
			record = r.(map[string]any)
			if name := scope.(map[string]any)["scope"].(map[string]any)["name"]; name != "go.laravel.com/web" {
				t.Errorf("scope name = %v, want the package that logged", name)
			}
		}
	}
	if record == nil {
		t.Fatal("the log record of the failed request was not sent")
	}
	if record["severityNumber"] != float64(17) {
		t.Errorf("severityNumber = %v, want 17 (error)", record["severityNumber"])
	}
	if span := spans(all)["GET /fail"]; record["traceId"] != span["traceId"] {
		t.Errorf("log traceId = %v, want the request's trace %v", record["traceId"], span["traceId"])
	}
}

func TestPackage_reportsReturnedErrors(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Get("/fail").AssertStatus(http.StatusInternalServerError)
	all := flush()

	report := find(t, all, "/v1/errors")
	for key, want := range map[string]any{
		"exceptionClass":     "error",
		"message":            "database is down",
		"handled":            true,
		"overriddenGrouping": "exception_message_and_class",
	} {
		if report[key] != want {
			t.Errorf("%s = %v, want %v", key, report[key], want)
		}
	}
	wantAttributes(t, report["attributes"].(map[string]any), map[string]any{
		"flare.entry_point.type":               "web",
		"flare.entry_point.handler.identifier": "GET /fail",
		"http.route":                           "/fail",
		"http.request.method":                  "GET",
		"service.name":                         "shop",
	})

	span := spans(all)["GET /fail"]
	events, _ := span["events"].([]any)
	linked := false
	for _, event := range events {
		if typed(event.(map[string]any)["attributes"])["exception.id"] == report["trackingUuid"] {
			linked = true
		}
	}
	if !linked {
		t.Error("the request span has no exception event with the report's tracking UUID")
	}
	for _, key := range []string{"traceId", "spanId"} {
		if report[key] != span[key] {
			t.Errorf("report %s = %v, want the request span's %v", key, report[key], span[key])
		}
	}
	if report["traceSampled"] != true {
		t.Errorf("traceSampled = %v, want true", report["traceSampled"])
	}
}

func TestPackage_reportsPanics(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Get("/panic").AssertStatus(http.StatusInternalServerError)

	report := find(t, flush(), "/v1/errors")
	if report["message"] != "out of coffee" || report["handled"] != false {
		t.Errorf("report = %v / handled %v, want the unhandled panic", report["message"], report["handled"])
	}
	if _, overridden := report["overriddenGrouping"]; overridden {
		t.Error("a panic has its own stack, so grouping must not be overridden")
	}
	top := report["stacktrace"].([]any)[0].(map[string]any)
	if top["method"] != "brew" || top["isApplicationFrame"] != true {
		t.Errorf("top frame = %v, want the handler that panicked", top)
	}
	if route := report["attributes"].(map[string]any)["http.route"]; route != "/panic" {
		t.Errorf("http.route = %v, want /panic", route)
	}
}

func TestPackage_reportsFailedJobs(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Attempt(failingJob{})
	all := flush()

	report := find(t, all, "/v1/errors")
	if report["message"] != "mail server is down" {
		t.Errorf("message = %v", report["message"])
	}
	job := "github.com/spatie/flare-client-go/flarelaravel.failingJob"
	wantAttributes(t, report["attributes"].(map[string]any), map[string]any{
		"flare.entry_point.type":            "queue",
		"flare.entry_point.value":           job,
		"laravel.job.name":                  job,
		"laravel.job.queue.name":            "default",
		"laravel.job.queue.connection_name": "sync",
		"laravel.job.attempts":              float64(1),
	})
}

func TestPackage_reportsFailedCommands(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Command("import")

	report := find(t, flush(), "/v1/errors")
	if report["message"] != "import failed" {
		t.Errorf("message = %v", report["message"])
	}
}

func TestPackage_withoutKeySendsNothing(t *testing.T) {
	app, flush := newApp(t, "")

	app.Get("/users/7").AssertOK()
	app.Get("/fail").AssertStatus(http.StatusInternalServerError)

	if all := flush(); len(all) != 0 {
		t.Fatalf("got %d requests to Flare without a key", len(all))
	}
}

func TestPackage_testCommand(t *testing.T) {
	t.Run("sends a test error", func(t *testing.T) {
		app, flush := newApp(t, "test-key")

		app.Command("flare:test").AssertSuccessful().AssertErrorOutputContains("Sent a test error to Flare")

		report := find(t, flush(), "/v1/errors")
		if report["exceptionClass"] != "FlareTestError" {
			t.Errorf("exceptionClass = %v, want FlareTestError", report["exceptionClass"])
		}
	})

	t.Run("fails without a key", func(t *testing.T) {
		app, flush := newApp(t, "")

		app.Command("flare:test").AssertExitCode(1).AssertErrorOutputContains("FLARE_KEY is not set")

		if all := flush(); len(all) != 0 {
			t.Fatalf("got %d requests to Flare without a key", len(all))
		}
	})
}

func TestExplain(t *testing.T) {
	refused := explain(&flare.HTTPError{Path: "/v1/errors", StatusCode: http.StatusUnauthorized})
	if !strings.Contains(refused, "did not accept the API key") {
		t.Errorf("explain(401) = %q", refused)
	}
	if other := explain(errors.New("no route to host")); !strings.Contains(other, "no route to host") {
		t.Errorf("explain = %q, want the cause", other)
	}
}

func TestInstall(t *testing.T) {
	options := Install(laravel.Options{})
	if len(options.Packages) != 1 || options.TracerProvider == nil {
		t.Fatal("Install must add the package and the tracer provider")
	}

	kept := Install(laravel.Options{TracerProvider: New().TracerProvider()})
	if _, ours := kept.TracerProvider.(tracerProvider); !ours || kept.TracerProvider.(tracerProvider).pkg == kept.Packages[0] {
		t.Error("Install must keep a tracer provider that the options already set")
	}
}

func TestPackage_Shutdown(t *testing.T) {
	var reports atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/errors" {
			reports.Add(1)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)

	// The application has its own tracer provider, so Laravel does not
	// shut Flare down.
	pkg := New()
	app := laraveltest.New(t, laravel.Options{
		Routes:         laravel.Routes{Web: routes},
		Packages:       []laravel.Package{pkg},
		TracerProvider: sdktrace.NewTracerProvider(),
	}, laraveltest.Env(map[string]string{"FLARE_KEY": "test-key", "FLARE_URL": server.URL}))

	app.Get("/fail").AssertStatus(http.StatusInternalServerError)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pkg.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if reports.Load() != 1 {
		t.Fatalf("got %d reports after Shutdown, want 1", reports.Load())
	}
	if err := New().Shutdown(ctx); err != nil {
		t.Errorf("Shutdown before the application started: %v", err)
	}
}

func TestPackage_showsWhereAnErrorWasReturned(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.Get("/fail").AssertStatus(http.StatusInternalServerError)

	report := find(t, flush(), "/v1/errors")
	stack, _ := report["stacktrace"].([]any)
	if len(stack) != 1 {
		t.Fatalf("got %d frames, want the one place Laravel logged", len(stack))
	}
	top, _ := stack[0].(map[string]any)
	if file, _ := top["file"].(string); !strings.HasSuffix(file, "flarelaravel/flare_test.go") {
		t.Errorf("file = %v, want the file of the handler", top["file"])
	}
	if top["isApplicationFrame"] != true {
		t.Error("the frame is not an application frame")
	}
	if top["codeSnippet"] == nil {
		t.Error("the frame has no code snippet")
	}
}

func TestLocations(t *testing.T) {
	var seen locations
	logger := slog.New(&seen)

	logger.Error("database is down", "location", "/app/web.go:12", "type", "*errors.errorString")
	logger.Error("not an error line", "location", "/app/web.go:99")
	logger.Info("database is down", "location", "/app/other.go:1", "type", "x")

	if got := seen.take("database is down"); got != "/app/web.go:12" {
		t.Errorf("take = %q, want the logged location", got)
	}
	if got := seen.take("database is down"); got != "" {
		t.Errorf("second take = %q, want nothing", got)
	}
	if got := seen.take("not an error line"); got != "" {
		t.Errorf("take = %q for a line that is not Laravel's error line", got)
	}
}

// customer is the user model of the test application.
type customer struct {
	ID    int64
	Name  string
	Email string
}

func (c customer) AuthIdentifier() string { return strconv.FormatInt(c.ID, 10) }

func (customer) AuthPassword() string { return "" }

func (customer) AuthRememberToken() string { return "" }

func TestPackage_reportsTheLoggedInUser(t *testing.T) {
	app, flush := newApp(t, "test-key", WithUser(func(user *customer) User {
		return User{Email: user.Email, Name: user.Name, Attributes: map[string]any{"plan": "pro"}}
	}))

	app.ActingAs(&customer{ID: 7, Name: "Ada", Email: "ada@example.com"}).
		Get("/fail").AssertStatus(http.StatusInternalServerError)

	attributes := find(t, flush(), "/v1/errors")["attributes"].(map[string]any)
	wantAttributes(t, attributes, map[string]any{
		"user.id":        "7",
		"user.email":     "ada@example.com",
		"user.full_name": "Ada",
	})
	if plan := attributes["user.attributes"].(map[string]any)["plan"]; plan != "pro" {
		t.Errorf("user.attributes.plan = %v, want pro", plan)
	}
}

func TestPackage_reportsOnlyTheIDWithoutWithUser(t *testing.T) {
	app, flush := newApp(t, "test-key")

	app.ActingAs(&customer{ID: 7, Email: "ada@example.com"}).Get("/fail")

	attributes := find(t, flush(), "/v1/errors")["attributes"].(map[string]any)
	if attributes["user.id"] != "7" {
		t.Errorf("user.id = %v, want 7", attributes["user.id"])
	}
	if _, ok := attributes["user.email"]; ok {
		t.Error("user.email is sent without WithUser")
	}
}

func TestPackage_reportsNoUserForGuests(t *testing.T) {
	// The describe function is for another type than the one that logs in.
	app, flush := newApp(t, "test-key", WithUser(func(*struct{ ID int64 }) User {
		return User{Email: "wrong@example.com"}
	}))

	app.Get("/fail")
	app.ActingAs(&customer{ID: 7}).Get("/fail")

	for _, s := range flush() {
		if s.path != "/v1/errors" {
			continue
		}
		if _, ok := s.body["attributes"].(map[string]any)["user.email"]; ok {
			t.Error("user.email is sent for a guest or for another user type")
		}
	}
}
