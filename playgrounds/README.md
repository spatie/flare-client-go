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

A small Laravel Go app with `flarelaravel.Install`. It needs Go 1.27 and has no database: jobs run inside the request.

```sh
cd playgrounds/laravel
cp .env.example .env
go run . key:generate
```

Set `FLARE_KEY` in `.env`, then start the server:

```sh
go run . serve
```

The app listens on http://localhost:8000.

Set `FLARE_URL` in `.env` to send to another address than Flare's, such as `https://flareapp.io.test`.

| Route or command | What it tries |
|---|---|
| `/error` | An error that the handler returns. |
| `/report` | An error reported with `r.Report`, without failing the request. |
| `/panic` | A panic that Laravel recovers. |
| `/log` | Two log records, linked to the trace of the request. |
| `/job` | A queued job. It fails when the order number is odd. |
| `/users/7` | A route with a parameter. |
| `go run . shop:daily-report` | A command that fails. |
