# Gin

The middleware traces each request and reports panics. It is a separate Go module, so install it next to the client:

```sh
go get github.com/spatie/flare-client-go/flaregin
```

```go
import "github.com/spatie/flare-client-go/flaregin"

router := gin.Default()
router.Use(flaregin.Middleware(client))

router.GET("/users/:id", showUser)
router.Run(":8080")
```

See [Getting started](getting-started.md) for how to create the client.

## Report errors in a handler

Report errors with the request's context. Flare then links the error to the request and its trace:

```go
client.Report(c.Request.Context(), err)
```

Do not pass `c` itself. The request and the trace are in `c.Request.Context()`, and `c` only reads from it when `ContextWithFallback` is on.

## Good to know

- **Add the middleware after `gin.Recovery()`.** Flare reports a panic and then lets it continue, so Gin's recovery still answers with a 500. `gin.Default()` adds the recovery for you. When the recovery comes after this middleware, panics are not reported.
- **Route names come from Gin's routes**, such as `/users/:id`. A request without a matching route is named after the HTTP method only.
- **Errors added with `c.Error` are not reported.** Report them with `client.Report`.
- **Request headers and bodies are not sent.** The URL with its query string, the user agent and the client's IP address are sent.
- **The client's IP address is the address of the connection.** Gin's trusted proxies are not used.
- **URLs are redacted as with `net/http`.** See [net/http](net-http.md#good-to-know) for the rules, and for the options that change them.
- **Long URLs and user agents are cut** at 2,048 bytes.
