# flare-client-go

Go client for Flare (flareapp.io): errors, logs, and traces.

## Layout

- `/` — package `flare`: client, error reports, OpenTelemetry trace and log setup.
- `/flarehttp` — `net/http` middleware. Same module as the root.
- `/flarelaravel` — Laravel Go integration. Separate Go module, needs Go 1.27.
- `/docs` — user documentation. The README links to it.

## Commands

- `make test` — tests for both modules
- `make lint` — golangci-lint for both modules
- `make fmt` — format
- `make tidy` — `go mod tidy` for both modules

## Go development

Before any Go coding, review, debugging, troubleshooting, or setup task, load the `samber/cc-skills-golang@golang-how-to` skill first — it routes to whichever other Go skills the task needs.
