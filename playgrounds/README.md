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

A Laravel Go shop app with `flarelaravel.Install` in `main.go`. The app comes from the Laravel installer (`laravel new example-app --go`). It has the same test scenarios as the Laravel playground of the Rust client. Some routes make mistakes on purpose, such as N+1 queries and a failing query, so that Flare has something to show.

It needs Go 1.27, Node.js and PostgreSQL.

### Set up

```sh
cd playgrounds/laravel
cp .env.example .env
go run . key:generate
createdb flare_playground
go run . migrate:fresh --seed
npm install
npm run build
```

Set `FLARE_KEY` and, if needed, `DATABASE_URL` in `.env`. Set `FLARE_URL` to send to another address than Flare's, such as `https://flareapp.io.test`.

The seed data is 24 customers, 30 products and 120 orders. It is the same on each run.

### Run

Start each part in its own terminal:

```sh
go run . serve
go run . queue:work
go run . schedule:work   # optional
```

The app listens on http://localhost:8000. `./traffic.sh` sends a mix of requests to the server, like the visitors of a shop do.

### What each part tries

| Route or command | What it tries |
|---|---|
| `/error` | An error that the handler returns. |
| `/report` | An error reported with `r.Report`, without failing the request. |
| `/panic` | A panic that Laravel recovers. |
| `/log` | Two log records, linked to the trace of the request. |
| `/login/1`, `/logout` | Logs a user in and out. After a login, the reports of the web routes show that user. |
| `/api/users`, `/api/users/1`, `/api/users/1/orders` | One query, a query with a bound value, and two queries in one request. |
| `/api/query-error` | A query that fails, because the table does not exist. |
| `/api/shop/dashboard` | Four queries at the same time, the cache and an N+1 query pattern. |
| `/api/shop/products` | A list that the cache keeps for 30 seconds. |
| `/api/shop/search/lamp` | A search query and a log record. |
| `/api/shop/orders/7` | An N+1 query pattern. An unknown order gives a 404. |
| `/api/shop/customers/3/history` | Two queries for each order, and a slow value from the cache. |
| `/api/shop/reports/sales` | About 30 queries and a slow step, so the route is slow. |
| `POST /api/shop/checkout` | Validation, an outgoing HTTP request, a transaction, two queued jobs and background work. Some cards are declined (402), and sometimes the payment provider is down (500). |
| `POST /api/payments/charges` | The fake payment provider that the checkout calls. |
| `/api/queue/job`, `failing`, `delayed`, `chain`, `batch` | One job, a job that fails three times, a delayed job, a chain and a batch. |
| `go run . shop:daily-report` | A command with one query for each product. The schedule runs it every minute. |
| `go run . shop:send-newsletter` | A command that dispatches a job for each customer. |
| `go run . import` | A command that logs one record. |
| `go run . flare:test` | The command of `flarelaravel` that sends a test error and tells you if Flare accepted it. |

The confirmation mail fails for every seventh order, so Flare gets a report of a failed job.

A checkout body looks like this:

```json
{"customer": 1, "items": [{"product": 1, "quantity": 2}]}
```

### Notes

- To see a logged-in user on a report, log in and then send an error with the same session cookie. Only the web routes have a session.

  ```sh
  curl -c storage/app/cookies.txt http://localhost:8000/login/1
  curl -b storage/app/cookies.txt http://localhost:8000/error
  ```
- The playground has its own `.golangci.yml`, because the code of the installer does not follow this repository's lint rules.
- `make test` skips the playground, because its tests need a database.
