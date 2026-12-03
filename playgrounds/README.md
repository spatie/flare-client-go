# Playgrounds

Small apps to try the Flare client by hand. Each one uses the client from this repository, so a change in the client shows up at once.

Each playground sends every trace (sample rate 1). With an empty `FLARE_KEY`, nothing is sent.

## net/http

A plain `net/http` app with the `flarehttp` middleware.

```sh
cd playgrounds/http
FLARE_KEY=your-private-api-key go run .
```

The app listens on http://127.0.0.1:3000 and prints to the terminal when sending to Flare fails.

| Route | What it tries |
|---|---|
| `/error` | A handled error with extra attributes. |
| `/panic` | A panic that the middleware reports. |
| `/log` | Two log records, linked to the trace of the request. |
| `/slow` | A trace with child spans. |
| `/users/7` | A route with a parameter. |

Set `FLARE_URL` to send to another address than Flare's, such as `https://flareapp.io.test`.

## Laravel Go

A Laravel Go app made with the Laravel installer (`laravel new example-app --go`), with `flarelaravel.Install` added in `main.go`. The demo routes are in `handlers/demo`.

It needs Go 1.27, Node.js and PostgreSQL.

```sh
cd playgrounds/laravel
cp .env.example .env
go run . key:generate
createdb flare_playground
go run . migrate
npm install
npm run build
```

Set `FLARE_KEY` and, if needed, `DATABASE_URL` in `.env`. Then start the server and a queue worker, each in its own terminal:

```sh
go run . serve
go run . queue:work
```

The app listens on http://localhost:8000.

Set `FLARE_URL` in `.env` to send to another address than Flare's, such as `https://flareapp.io.test`.

| Route or command | What it tries |
|---|---|
| `/error` | An error that the handler returns. |
| `/report` | An error reported with `r.Report`, without failing the request. |
| `/panic` | A panic that Laravel recovers. |
| `/log` | Two log records, linked to the trace of the request. |
| `/job` | A queued job. The worker fails it when the order number is odd. |
| `/users/7` | A route with a parameter. |
| `go run . shop:daily-report` | A command that fails. |

The installer's own files are unchanged, apart from `main.go`, `routes/web.go`, `jobs/jobs.go`, `commands/commands.go`, `go.mod` and `.env.example`. The playground has its own `.golangci.yml`, because the generated code does not follow this repository's lint rules.
