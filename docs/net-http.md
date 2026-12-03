# net/http

The middleware traces each request and reports panics.

```go
import "github.com/spatie/flare-client-go/flarehttp"

mux := http.NewServeMux()
mux.HandleFunc("GET /users/{id}", showUser)

http.ListenAndServe(":8080", flarehttp.Middleware(client)(mux))
```

See [Getting started](getting-started.md) for how to create the client.

## Report errors in a handler

Report errors with the request's context. Flare then links the error to the request and its trace:

```go
client.Report(r.Context(), err)
```

## Good to know

- **Route names come from `http.ServeMux` patterns.** With other routers, spans are named after the HTTP method only.
- **Request headers and bodies are not sent.** The URL with its query string, the user agent and the client's IP address are sent.
- **Credentials in URLs are redacted.** The user name, the password, and the values of signed URL parameters, such as `X-Amz-Signature` and `signature`, become `REDACTED`. Other query values are sent as they are.
- **Use `flare.WithCensoredClientIPs()`** to leave out the client's IP address.
- **Long URLs and user agents are cut** at 2,048 bytes.
- **A panic continues after it is reported.** The server handles it as it would without the middleware.
- **WebSocket upgrades and streaming keep working.** The middleware passes `Hijack`, `Flush` and `Push` on to the server.
