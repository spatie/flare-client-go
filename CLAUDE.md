# flare-client-go

Go client for Flare (flareapp.io): errors, logs, and traces.

## Layout

- `/` — package `flare`: client, error reports, OpenTelemetry trace and log setup.
- `/flarehttp` — `net/http` middleware. Same module as the root.
- `/flaregin` — Gin middleware. Separate Go module, so the root module does not depend on Gin. It requires a released version of the root module. Its tags are `flaregin/vX.Y.Z`.
- `/flarelaravel` — Laravel Go integration. Separate Go module, needs Go 1.27. It requires a released version of the root module. To try it with local root changes, run `go work init . ./flarelaravel` (`go.work` is ignored by git). Its tags are `flarelaravel/vX.Y.Z`.
- `/docs` — user documentation. The README links to it.
- `/playgrounds` — small apps to try the client by hand. Each is its own Go module.

## Commands

- `make test` — tests for all modules
- `make lint` — golangci-lint for all modules
- `make fmt` — format
- `make tidy` — `go mod tidy` for all modules

## Releasing

Follow `RELEASING.md` step by step. A pushed tag is permanent, so ask before each tag push.
