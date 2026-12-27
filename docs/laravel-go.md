# Laravel Go

The integration needs Go 1.27 or later and Laravel Go v0.7.0 or later. When upgrading an existing application, follow Laravel's [upgrade guide](https://github.com/laravel/go-framework/blob/v0.7.0/docs/upgrade.md), applying every section since your current version.

## Upgrading to flarelaravel/v0.3.3

Apply the framework's v0.6 and v0.7 steps in order. Check inferred table and resource parameter names, rename `Middleware.Proxies` to `TrustedProxies`, and use the exact constructor return type when resolving pointer services. Laravel now rejects incorrectly declared optional command and job methods at startup. Compare `numeric.Decimal` values with `Equal` or `Cmp`, and give chain failure callbacks a `Catch(context.Context, error) error` method.

Review the framework's behavior changes before deploying, including automatic login throttling, per-parent relationship limits, MySQL upsert and deadlock handling, `ASSET_URL`, and unattended prompt defaults. The integration's `Install` and configuration APIs are unchanged.

## Upgrading from before v0.5

Mailables' `Build`, notifications' `Messages` and `validation.Input.Mismatches` receive a `context.Context` first.

Lost database connections now trigger one query retry outside transactions, including writes. Protect writes that must not repeat with a unique index or equivalent idempotency protection. Guest and login rate limits group IPv6 addresses by `/64`. Custom IP-based rate-limit keys can use `r.IPNetwork()`.

Applications upgrading from before v0.4 must also migrate relationship APIs and implement `auth.Authenticatable` on their user type. Keep `AuthIdentifier` equal to the previous textual ID so existing sessions still match.

```sh
go get github.com/spatie/flare-client-go/flarelaravel
```

Wrap the application's options in `main.go`:

```go
package main

import (
	laravel "go.laravel.com"

	"github.com/spatie/flare-client-go/flarelaravel"

	"app/bootstrap"
)

func main() {
	laravel.Run(flarelaravel.Install(bootstrap.Options()))
}
```

Add your key to `.env`:

```ini
FLARE_KEY=your-private-api-key
```

Then send a test error to see that the setup works:

```sh
go run . flare:test
```

The error shows up in your Flare project within a few seconds. When sending fails, the command tells you why, such as a missing or wrong key.

## What is sent

- **Errors:** server errors, recovered panics, and failed commands, jobs, and scheduled tasks. Errors you report with `r.Report(err)` or `laravel.Report(ctx, err)` are included.
- **Logs:** everything the application logs through `slog`, next to your existing log channels.
- **Traces:** the spans Laravel creates for requests, queries, jobs, commands, cache, mail, and outgoing HTTP calls.

## Configuration

| Variable | Use | Default |
|---|---|---|
| `FLARE_KEY` | Private API key of the project. Without it nothing is sent. | empty |
| `FLARE_TRACE_SAMPLE_RATE` | Share of traces to send, from 0 to 1. | `0.1` |
| `FLARE_URL` | Base URL of the Flare ingestion API. | `https://ingress.flareapp.io` |

The service name and stage come from `APP_NAME` and `APP_ENV`. To set other [options](getting-started.md#options) in code, pass them to `Install`:

```go
flarelaravel.Install(bootstrap.Options(), flare.WithLogLevel(slog.LevelWarn))
```

## The logged-in user

Reports have the ID of the logged-in user. To also show the email address and the name, tell Flare how to read them from your user model:

```go
flarelaravel.Install(bootstrap.Options(),
	flarelaravel.WithUser(func(user *models.User) flarelaravel.User {
		return flarelaravel.User{Email: user.Email, Name: user.Name}
	}),
)
```

`User.Attributes` holds other values to show, such as a plan or a team.

A job or a command has no logged-in user, unless you set one with `auth.WithUser`.

## Good to know

- **`Install` replaces the trace exporter that the `OTEL_*` variables configure.**
- **If your options already set a `TracerProvider`, `Install` keeps yours.** Traces then do not go to Flare. Errors and logs still do, but errors are not linked to a trace. Laravel also no longer shuts Flare down, so what is queued when the application stops is lost. See [Your own tracer provider](#your-own-tracer-provider).
- **Credentials in URLs are redacted**, such as the `signature` of a signed URL.
- **Sensitive query parameters are redacted.** These are the parameters with the name `token`, `access_token`, `password`, `secret`, `key` or `api_key`, in any letter case. Pass `flare.WithCensoredQueryParameters("pin")` to `Install` to add your own names.
- **Pass `flare.WithCensoredClientIPs()` to `Install`** to leave out the client's IP address.
- **An error that a handler returns shows one line, not a stack trace.** Go errors carry no stack. Flare shows the place Laravel logs for the error: the line that returned it, or where the job or command is declared. Flare groups these errors by type and message. Panics show the full stack.
- **That place comes from Laravel's own error log line.** Laravel does not pass it to packages, so the integration reads it there. If a later Laravel version changes that line, these errors show the framework's stack again.

## Your own tracer provider

Laravel only shuts down the tracer provider in its options. If that is not Flare's, create the package yourself and call `Shutdown` before the application exits.

`laravel.Run` exits the process when a command fails, which skips deferred calls. So build and run the application yourself:

```go
func main() {
	pkg := flarelaravel.New()

	options := bootstrap.Options()
	options.Packages = append(options.Packages, pkg)

	app, err := laravel.New(options)
	if err != nil {
		log.Fatal(err)
	}

	err = app.Run(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = pkg.Shutdown(ctx)
	cancel()
	_ = app.Close()

	if err != nil {
		log.Fatal(err)
	}
}
```

Unlike `laravel.Run`, this example always exits with status 1 on failure.
