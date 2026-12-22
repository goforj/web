<p align="center">
  <img src="https://raw.githubusercontent.com/goforj/web/main/docs/assets/logo-speed-rocket.png" width="300" alt="goforj/web logo">
</p>

<p align="center">
  Fast HTTP routing, middleware, and WebSockets for Go.
</p>

<p align="center">
  <a href="https://pkg.go.dev/goforj.dev/web"><img src="https://pkg.go.dev/badge/goforj.dev/web.svg" alt="Go Reference"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT"></a>
  <a href="https://github.com/goforj/web/actions/workflows/ci.yml"><img src="https://github.com/goforj/web/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/go-1.26%2B-blue?logo=go" alt="Go 1.26 or newer"></a>
  <!-- goforj:release-badges:start -->
<a href="https://github.com/goforj/web/releases"><img src="https://img.shields.io/github/v/tag/goforj/web?label=version&sort=semver" alt="Latest release"></a>
  <a href="https://github.com/goforj/web/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fgoforj%2Fweb%2Frelease-badges%2Frelease.json&amp;query=%24.count&amp;label=releases&amp;color=blue" alt="Published GitHub release count"></a>
<!-- goforj:release-badges:end -->
  <a href="https://codecov.io/gh/goforj/web"><img src="https://codecov.io/gh/goforj/web/graph/badge.svg?token=Q0S6BVOM7R" alt="Coverage"></a>

</p>

<!-- goforj:navigation:start -->
<p align="center">
  <a href="#quick-start">Quick Start</a> ·
  <a href="#choose-an-entry-point">Adapters</a> ·
  <a href="#performance">Performance</a> ·
  <a href="#api-index">API</a>
</p>
<!-- goforj:navigation:end -->

`web` gives you routing, middleware, WebSockets, metrics, and testing tools for Go HTTP services.

Write handlers with a small, consistent API. Use Echo directly when you need more control.

## Installation

Requires Go 1.26 or newer.

```sh
go get goforj.dev/web
```

## Quick start

```go
package main

import (
	"fmt"
	"log"
	"net/http"

	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

// main serves the application over HTTP.
func main() {
	adapter := echoweb.New()
	router := adapter.Router()

	// Apply recovery and request IDs to all routes.
	router.Use(
		middleware.Recover(),
		middleware.RequestID(),
	)

	router.GET("/healthz", func(c web.Context) error {
		return c.Text(http.StatusOK, "ok")
	})

	// Read the user ID from the route parameter.
	router.GET("/users/:id", func(c web.Context) error {
		id := c.Param("id")
		return c.JSON(http.StatusOK, map[string]any{
			"id":   id,
			"name": fmt.Sprintf("user-%s", id),
		})
	})

	log.Fatal(http.ListenAndServe(":8080", adapter))
}
```

Start the server with `go run .`, then make requests from another shell:

```console
$ curl -s http://localhost:8080/healthz
ok
$ curl -s http://localhost:8080/users/42
{"id":"42","name":"user-42"}
```

The quick start owns the `http.Server` directly to keep the first example small. For cancellation-aware graceful shutdown, use [`echoweb.NewServer`](#graceful-server-lifecycle).

## Choose an entry point

| Start with | Use it when |
| --- | --- |
| `echoweb.New()` and `router.GET(...)` | Routes are registered directly and your application owns the `http.Server`. |
| `web.NewRouteGroup(...)` and `web.RegisterRoutes(...)` | Routes should be reusable declarations for grouped registration, reporting, and indexing. |
| `echoweb.NewServer(...)` | The adapter should register route groups and own graceful HTTP shutdown. |
| `echoweb.Wrap(engine)` | An existing Echo engine needs to expose the app-facing `web.Router` contract. |

## Package map

| Package | Purpose |
| --- | --- |
| [`web`](https://pkg.go.dev/goforj.dev/web) | Handler, context, router, route declaration, WebSocket, and route-reporting contracts. |
| [`adapter/echoweb`](https://pkg.go.dev/goforj.dev/web/adapter/echoweb) | Echo adapter, native escape hatches, and server lifecycle. |
| [`middleware`](https://pkg.go.dev/goforj.dev/web/middleware) | Authentication, security, routing, payload, compression, timeout, proxy, and rate-limit middleware. |
| [`webprometheus`](https://pkg.go.dev/goforj.dev/web/webprometheus) | HTTP metrics middleware, scrape handlers, and Pushgateway support. |
| [`webindex`](https://pkg.go.dev/goforj.dev/web/webindex) | Source-aware route manifests, diagnostics, schemas, and OpenAPI documents. |
| [`webtest`](https://pkg.go.dev/goforj.dev/web/webtest) | Isolated handler tests and OpenAPI response checks. |

## Common workflows

The quick start above is a complete program. The following recipes are focused excerpts; complete generated programs are available in [`examples`](examples).

### Declarative route groups

Route values keep registration data available for route reporting and source-aware tooling instead of burying every route in adapter calls.

```go
adapter := echoweb.New()

routes := []web.Route{
	web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error {
		return c.NoContent(http.StatusNoContent)
	}),
	web.NewRoute(http.MethodGet, "/users", func(c web.Context) error {
		return c.JSON(http.StatusOK, []map[string]any{{"id": 1}})
	}),
}

group := web.NewRouteGroup("/api", routes)
if err := web.RegisterRoutes(adapter.Router(), []web.RouteGroup{group}); err != nil {
	log.Fatal(err)
}
```

### Middleware phases

Use `Pre` for middleware that must change the request method or path before route matching. Method override, rewrite, and trailing-slash middleware belong in this phase. Use `Use` for middleware that wraps the matched request handler.

```go
router := echoweb.New().Router()

router.Pre(
	middleware.MethodOverride(),
	middleware.RemoveTrailingSlash(),
)

store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))
router.Use(
	middleware.Recover(),
	middleware.RequestID(),
	middleware.RateLimiter(store),
)
```

Middleware runs in registration order, so put recovery and request identity near the outside of the chain and keep a shared rate-limit store for the lifetime of the application.

### Graceful server lifecycle

`Server.Serve` listens until its context is cancelled, then shuts down with the configured timeout.

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

server, err := echoweb.NewServer(echoweb.ServerConfig{
	Addr: ":8080",
	RouteGroups: []web.RouteGroup{
		web.NewRouteGroup("/api", []web.Route{
			web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error {
				return c.NoContent(http.StatusNoContent)
			}),
		}),
	},
	ShutdownTimeout: 10 * time.Second,
})
if err != nil {
	log.Fatal(err)
}
if err := server.Serve(ctx); err != nil {
	log.Fatal(err)
}
```

### Test a handler

`webtest.NewContext` runs an isolated handler without booting a router or listener. Use the Echo adapter with `httptest` when the route mapping itself is part of the behavior under test.

```go
func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	ctx := webtest.NewContext(req, rec, "/healthz", nil)

	handler := func(c web.Context) error {
		return c.Text(http.StatusOK, "ok")
	}
	if err := handler(ctx); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected %d, got %d", http.StatusOK, rec.Code)
	}
	if rec.Body.String() != "ok" {
		t.Fatalf("expected ok, got %q", rec.Body.String())
	}
}
```

### Check an OpenAPI contract

Validate a response from any `http.Handler` against a self-contained OpenAPI JSON or YAML document. Pass your handler and document bytes to a normal Go test helper:

```go
func checkUserResponse(t *testing.T, handler http.Handler, spec []byte) {
	t.Helper()
	contract, err := webtest.NewOpenAPIContract(spec)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if err := contract.ValidateResponse(req, rec.Result()); err != nil {
		t.Fatal(err)
	}
}
```

Reuse the loaded contract across cases. Pass an `*http.Response` from a recorder or an HTTP client. If the document declares a server URL, use that URL in the request used for validation. Assert the expected status separately when a test should accept only one of the operation's documented responses.

### Expose Prometheus metrics

Use one metrics instance for both middleware and scraping. An explicit registry keeps collector ownership local to the application.

```go
registry := prometheus.NewRegistry()
metrics := webprometheus.MustNew(webprometheus.Config{
	Namespace:  "app",
	Registerer: registry,
	Gatherer:   registry,
})

router := echoweb.New().Router()
router.Use(metrics.Middleware())
router.GET("/metrics", metrics.Handler())
router.GET("/users", func(c web.Context) error {
	return c.JSON(http.StatusOK, []map[string]any{{"id": 1}})
})
```

### Generate a route manifest and OpenAPI document

Set `RouteCompositionPath` to the source file that assembles the application route groups. Scoping the index to that composition keeps unrelated fixtures and unused providers out of the published contract.

```go
manifest, err := webindex.RunCached(context.Background(), webindex.IndexOptions{
	Root:                 ".",
	RouteCompositionPath: "internal/http/routes.go",
	ProviderPackages:     []string{"example.com/accounts"},
	OutPath:              "build/webindex.json",
	DiagnosticsPath:      "build/webindex.diagnostics.json",
	OpenAPIPath:           "build/openapi.json",
	Strict:                true,
}, "build/webindex.cache")
if err != nil {
	log.Fatal(err)
}
log.Printf("indexed %d operations", len(manifest.Operations))
```

Use `ProviderPackages` when a mounted controller lives in a dependency. List its Go import path. The indexer follows only the methods mounted by the selected composition. Omit this field for Project-only indexing.

`RunCached` reuses a content-validated analysis snapshot while artifact publication remains changed-only; use `Run` when persistent caching is unnecessary. `Strict` promotes unresolved source evidence into an error instead of publishing an ambiguous contract. The returned manifest still contains structured diagnostics for reporting.

### Add a WebSocket route

WebSocket handlers use the same app-facing context plus a small connection contract.

```go
router := echoweb.New().Router()
router.GETWS("/ws", func(c web.Context, conn web.WebSocketConn) error {
	var message map[string]any
	if err := conn.ReadJSON(&message); err != nil {
		return err
	}
	return conn.WriteJSON(map[string]any{"echo": message})
})
```

## Echo escape hatches

Use [`echoweb.Wrap`](https://pkg.go.dev/goforj.dev/web/adapter/echoweb#Wrap) to adapt an existing Echo engine. `Adapter.Echo`, `echoweb.UnwrapContext`, and `Context.Native` provide access to Echo's native APIs for integrations.

If an application only needs Echo and benefits from its full native API everywhere, using Echo directly is reasonable. `web` earns its place when the smaller handler contract, route declarations, shared middleware surface, testing helpers, metrics, or source-aware indexing are useful application boundaries.

## Client IP trust

For backward compatibility, the Echo adapter initializes Echo's legacy IP extractor when an engine does not already have one. That extractor trusts forwarding headers without proxy checks, so configure it deliberately before using `Context.RealIP` for security, rate limiting, or auditing.

For a server reached directly by clients, use the network peer address:

```go
adapter := echoweb.New()
adapter.Echo().IPExtractor = echo.ExtractIPDirect()
```

Behind a trusted proxy, configure `echo.ExtractIPFromXFFHeader` or `echo.ExtractIPFromRealIPHeader` with trust options that match the deployment, and ensure the edge proxy removes client-supplied forwarding headers before adding its own.

## Request scheme and proxy trust

Echo 5.4 accepts scheme headers only from trusted peers. By default, loopback, link-local, private addresses and Unix sockets are trusted. Public clients cannot bypass `HTTPSRedirect` by claiming to use HTTPS.

A proxy connecting from a public address or `100.64.0.0/10` now needs explicit trust. Without it, TLS termination can cause redirect loops and suppress HSTS. Configure the actual proxy ranges through the underlying engine:

```go
// Replace this documentation range with the proxy's actual network.
_, proxyRange, err := net.ParseCIDR("203.0.113.0/24")
if err != nil {
    return err
}
adapter := echoweb.New()
adapter.Echo().SchemeExtractor = echo.ExtractSchemeFromHeaders(echo.TrustIPRange(proxyRange))
```

The proxy must overwrite client-supplied `X-Forwarded-Proto`. Scheme trust is independent of `IPExtractor`. For other security behavior changes, including static paths, JSONP callbacks and method overrides, review the [Echo 5.4 migration notes](https://github.com/labstack/echo/releases/tag/v5.4.0).

## Performance

<!-- bench:embed:start -->
<p align="center">
  <img src="docs/bench/framework_comparison.svg" alt="Go HTTP stack loopback and in-process performance comparison">
</p>

Whiskers in every panel show the observed sample minimum and maximum. The first panel measures single-core HTTP/1.1 loopback requests per second over a reused connection. The other panels measure in-process `ServeHTTP` operations per second, and their allocation figures cover the complete route and handler dispatch. Middleware details show the median paired latency added above the plaintext route measured in the same benchmark process. Each primary value is the median of 9 samples at `1s` with `GOMAXPROCS=1`.

Bars are scaled independently within each panel, and small differences should not be treated as rankings. These are microbenchmarks and loopback ceilings, not production capacity forecasts.

Measured with `go1.27.0` on `darwin/arm64` (Apple M4 Max), kernel `Darwin 25.5.0`, revision `0a6902484468`. Build settings: `CGO_ENABLED=1`, `GOARM64=v8.0`, `GODEBUG=(unset)`, `GOEXPERIMENT=(unset)`, `GOFLAGS=(unset)`. Benchmark inputs: `sha256:5847637da7cf286817564ca8d45d2f829ebefa1c8ee48b651129932edb4decc2`. Dependencies: net/http go1.27.0, GoForj Web local checkout, Echo v5.4.7, Gin v1.12.0, Chi v5.5.0, Gorilla Mux v1.8.1, httprouter v1.3.0, Laravel Go v0.3.0, Goravel v1.18.1-0.20261201083003-79597ac7b892, Goravel Gin v1.18.1-0.20261202094349-bc77abfe49b9.

Fiber is omitted because its `fasthttp` engine is not directly comparable in this shared `net/http` suite. See the [benchmark methodology](docs/bench/README.md) and [recorded sample rows](docs/bench/benchmarks_rows.json).

Regenerate the measurement and image with:

```sh
make bench-svg
```
<!-- bench:embed:end -->

## Test an HTTP handler

Pass your router or any other `http.Handler` to `webtest.NewClient`. Requests run in memory and include the handler's middleware.

```go
func TestPosts(t *testing.T) {
	app := echoweb.New()
	app.Router().GET("/posts", func(r web.Context) error {
		page, err := web.QueryInt(r, "page", 1)
		if err != nil {
			return err
		}
		return r.JSON(http.StatusOK, map[string]int{"page": page})
	})

	client := webtest.NewClient(t, app)
	var result struct{ Page int }
	client.Get("/posts").AssertStatus(http.StatusOK).DecodeJSON(&result)
	if result.Page != 1 {
		t.Fatalf("page = %d, want 1", result.Page)
	}
	client.Get("/posts?page=oops").AssertStatus(http.StatusBadRequest)
}
```

Use `PostJSON` to send a JSON body. For custom headers, cookies, or other HTTP methods, pass an `*http.Request` to `client.Do`. Each result exposes the original `httptest.ResponseRecorder` as `Recorder`.

## API

<!-- api:embed:start -->
## API Index

| Group | Functions |
|------:|:-----------|
| **Adapter** | [Adapter.Echo](#echoweb-adapter-echo) · [Adapter.Router](#echoweb-adapter-router) · [Adapter.ServeHTTP](#echoweb-adapter-servehttp) · [New](#echoweb-new) · [NewServer](#echoweb-newserver) · [Server.Router](#echoweb-server-router) · [Server.Serve](#echoweb-server-serve) · [Server.ServeHTTP](#echoweb-server-servehttp) · [UnwrapContext](#echoweb-unwrapcontext) · [UnwrapWebSocketConn](#echoweb-unwrapwebsocketconn) · [Wrap](#echoweb-wrap) |
| **Indexing** | [Run](#webindex-run) · [RunCached](#webindex-runcached) |
| **Middleware<br>Auth** | [BasicAuth](#middleware-basicauth) · [BasicAuthWithConfig](#middleware-basicauthwithconfig) · [CSRF](#middleware-csrf) · [CSRFWithConfig](#middleware-csrfwithconfig) · [CreateExtractors](#middleware-createextractors) · [KeyAuth](#middleware-keyauth) · [KeyAuthWithConfig](#middleware-keyauthwithconfig) |
| **Middleware<br>Compression** | [Compress](#middleware-compress) · [Decompress](#middleware-decompress) · [DecompressWithConfig](#middleware-decompresswithconfig) · [Gzip](#middleware-gzip) · [GzipWithConfig](#middleware-gzipwithconfig) |
| **Middleware<br>Method Override** | [MethodFromForm](#middleware-methodfromform) · [MethodFromHeader](#middleware-methodfromheader) · [MethodFromQuery](#middleware-methodfromquery) · [MethodOverride](#middleware-methodoverride) · [MethodOverrideWithConfig](#middleware-methodoverridewithconfig) |
| **Middleware<br>Path Rewriting** | [AddTrailingSlash](#middleware-addtrailingslash) · [AddTrailingSlashWithConfig](#middleware-addtrailingslashwithconfig) · [RemoveTrailingSlash](#middleware-removetrailingslash) · [RemoveTrailingSlashWithConfig](#middleware-removetrailingslashwithconfig) · [Rewrite](#middleware-rewrite) · [RewriteWithConfig](#middleware-rewritewithconfig) |
| **Middleware<br>Payloads** | [BodyDump](#middleware-bodydump) · [BodyDumpWithConfig](#middleware-bodydumpwithconfig) · [BodyLimit](#middleware-bodylimit) · [BodyLimitWithConfig](#middleware-bodylimitwithconfig) · [ErrorBodyDump](#middleware-errorbodydump) · [ErrorBodyDumpWithConfig](#middleware-errorbodydumpwithconfig) |
| **Middleware<br>Proxying** | [NewRandomBalancer](#middleware-newrandombalancer) · [NewRoundRobinBalancer](#middleware-newroundrobinbalancer) · [Proxy](#middleware-proxy) · [ProxyWithConfig](#middleware-proxywithconfig) |
| **Middleware<br>Rate Limiting** | [NewRateLimiterMemoryStore](#middleware-newratelimitermemorystore) · [NewRateLimiterMemoryStoreWithConfig](#middleware-newratelimitermemorystorewithconfig) · [RateLimiter](#middleware-ratelimiter) · [RateLimiterMemoryStore.Allow](#middleware-ratelimitermemorystore-allow) · [RateLimiterWithConfig](#middleware-ratelimiterwithconfig) |
| **Middleware<br>Redirects** | [HTTPSNonWWWRedirect](#middleware-httpsnonwwwredirect) · [HTTPSNonWWWRedirectWithConfig](#middleware-httpsnonwwwredirectwithconfig) · [HTTPSRedirect](#middleware-httpsredirect) · [HTTPSRedirectWithConfig](#middleware-httpsredirectwithconfig) · [HTTPSWWWRedirect](#middleware-httpswwwredirect) · [HTTPSWWWRedirectWithConfig](#middleware-httpswwwredirectwithconfig) · [NonWWWRedirect](#middleware-nonwwwredirect) · [NonWWWRedirectWithConfig](#middleware-nonwwwredirectwithconfig) · [WWWRedirect](#middleware-wwwredirect) · [WWWRedirectWithConfig](#middleware-wwwredirectwithconfig) |
| **Middleware<br>Reliability** | [Recover](#middleware-recover) · [RecoverWithConfig](#middleware-recoverwithconfig) |
| **Middleware<br>Request Lifecycle** | [ContextTimeout](#middleware-contexttimeout) · [ContextTimeoutWithConfig](#middleware-contexttimeoutwithconfig) · [DefaultSkipper](#middleware-defaultskipper) · [RequestID](#middleware-requestid) · [RequestIDWithConfig](#middleware-requestidwithconfig) · [RequestLoggerWithConfig](#middleware-requestloggerwithconfig) · [Timeout](#middleware-timeout) · [TimeoutWithConfig](#middleware-timeoutwithconfig) |
| **Middleware<br>Security** | [CORS](#middleware-cors) · [CORSWithConfig](#middleware-corswithconfig) · [Secure](#middleware-secure) · [SecureWithConfig](#middleware-securewithconfig) |
| **Middleware<br>Static Files** | [Static](#middleware-static) · [StaticWithConfig](#middleware-staticwithconfig) |
| **Prometheus** | [Default](#webprometheus-default) · [Handler](#webprometheus-handler) · [Metrics.Handler](#webprometheus-metrics-handler) · [Metrics.Middleware](#webprometheus-metrics-middleware) · [Middleware](#webprometheus-middleware) · [MustNew](#webprometheus-mustnew) · [New](#webprometheus-new) · [RunPushGatewayGatherer](#webprometheus-runpushgatewaygatherer) · [WriteGatheredMetrics](#webprometheus-writegatheredmetrics) |
| **Request parameters** | [ParamInt64](#paramint64) · [QueryBool](#querybool) · [QueryInt](#queryint) |
| **Route Reporting** | [BuildRouteEntries](#buildrouteentries) · [RenderRouteTable](#renderroutetable) |
| **Routing** | [MountRouter](#mountrouter) · [NewRoute](#newroute) · [NewRouteGroup](#newroutegroup) · [NewWebSocketRoute](#newwebsocketroute) · [RegisterRoutes](#registerroutes) · [Route.Handler](#route-handler) · [Route.HandlerName](#route-handlername) · [Route.IsWebSocket](#route-iswebsocket) · [Route.Method](#route-method) · [Route.MiddlewareNames](#route-middlewarenames) · [Route.Middlewares](#route-middlewares) · [Route.Path](#route-path) · [Route.WebSocketHandler](#route-websockethandler) · [Route.WithMiddlewareNames](#route-withmiddlewarenames) · [RouteGroup.MiddlewareNames](#routegroup-middlewarenames) · [RouteGroup.Middlewares](#routegroup-middlewares) · [RouteGroup.RoutePrefix](#routegroup-routeprefix) · [RouteGroup.Routes](#routegroup-routes) · [RouteGroup.WithMiddlewareNames](#routegroup-withmiddlewarenames) |
| **Testing** | [Client.Do](#webtest-client-do) · [Client.Get](#webtest-client-get) · [Client.PostJSON](#webtest-client-postjson) · [NewClient](#webtest-newclient) · [NewContext](#webtest-newcontext) · [NewOpenAPIContract](#webtest-newopenapicontract) · [OpenAPIContract.ValidateResponse](#webtest-openapicontract-validateresponse) · [Result.AssertStatus](#webtest-result-assertstatus) · [Result.DecodeJSON](#webtest-result-decodejson) |


## API Reference

_Generated from public API comments and examples._

### Adapter

#### <a id="echoweb-adapter-echo"></a>echoweb.Adapter.Echo

Echo returns the underlying Echo engine.

```go
adapter := echoweb.New()
fmt.Println(adapter.Echo() != nil)
// true
```

#### <a id="echoweb-adapter-router"></a>echoweb.Adapter.Router

Router returns the app-facing router contract.

```go
adapter := echoweb.New()
fmt.Println(adapter.Router() != nil)
// true
```

#### <a id="echoweb-adapter-servehttp"></a>echoweb.Adapter.ServeHTTP

ServeHTTP exposes the adapter as a standard http.Handler.

```go
adapter := echoweb.New()
adapter.Router().GET("/healthz", func(c web.Context) error { return c.NoContent(http.StatusNoContent) })
rr := httptest.NewRecorder()
req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
adapter.ServeHTTP(rr, req)
fmt.Println(rr.Code)
// 204
```

#### <a id="echoweb-new"></a>echoweb.New

New creates a new Echo-backed web adapter.

```go
adapter := echoweb.New()
fmt.Println(adapter.Router() != nil, adapter.Echo() != nil)
// true true
```

#### <a id="echoweb-newserver"></a>echoweb.NewServer

NewServer creates an Echo-backed server from web route groups and mounts.

```go
server, err := echoweb.NewServer(echoweb.ServerConfig{
	RouteGroups: []web.RouteGroup{
		web.NewRouteGroup("/api", []web.Route{
			web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return c.NoContent(http.StatusNoContent) }),
		}),
	},
})

fmt.Println(err == nil, server.Router() != nil)
// true true
```

#### <a id="echoweb-server-router"></a>echoweb.Server.Router

Router exposes the app-facing router contract.

```go
server, _ := echoweb.NewServer(echoweb.ServerConfig{})
fmt.Println(server.Router() != nil)
// true
```

#### <a id="echoweb-server-serve"></a>echoweb.Server.Serve

Serve starts the server and gracefully shuts it down when ctx is cancelled.

```go
server, _ := echoweb.NewServer(echoweb.ServerConfig{Addr: "127.0.0.1:0"})
ctx, cancel := context.WithCancel(context.Background())
cancel()
fmt.Println(server.Serve(ctx) == nil)
// true
```

#### <a id="echoweb-server-servehttp"></a>echoweb.Server.ServeHTTP

ServeHTTP exposes the server as an http.Handler for tests and local probing.

```go
server, _ := echoweb.NewServer(echoweb.ServerConfig{
	RouteGroups: []web.RouteGroup{
		web.NewRouteGroup("/api", []web.Route{
			web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return c.NoContent(http.StatusNoContent) }),
		}),
	},
})

rr := httptest.NewRecorder()
req := httptest.NewRequest(http.MethodGet, "/api/healthz", nil)
server.ServeHTTP(rr, req)
fmt.Println(rr.Code)
// 204
```

#### <a id="echoweb-unwrapcontext"></a>echoweb.UnwrapContext

UnwrapContext returns the native Echo context, including through wrappers that delegate Native.

```go
adapter := echoweb.New()

adapter.Router().GET("/healthz", func(c web.Context) error {
	_, ok := echoweb.UnwrapContext(c)
	fmt.Println(ok)
	// true
	return c.NoContent(http.StatusOK)
})

rr := httptest.NewRecorder()
req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
adapter.ServeHTTP(rr, req)
```

#### <a id="echoweb-unwrapwebsocketconn"></a>echoweb.UnwrapWebSocketConn

UnwrapWebSocketConn returns the underlying gorilla websocket connection.

```go
_, ok := echoweb.UnwrapWebSocketConn(nil)
fmt.Println(ok)
// false
```

#### <a id="echoweb-wrap"></a>echoweb.Wrap

Wrap exposes an existing Echo engine through the web.Router contract.

```go
adapter := echoweb.Wrap(nil)
fmt.Println(adapter.Echo() != nil)
// true
```

### Indexing

#### <a id="webindex-run"></a>webindex.Run

Run indexes API metadata from source and writes artifacts.

```go
manifest, err := webindex.Run(context.Background(), webindex.IndexOptions{
	Root:    ".",
	OutPath: "webindex.json",
})

fmt.Println(err == nil, manifest.Version != "")
// true true
```

#### <a id="webindex-runcached"></a>webindex.RunCached

RunCached indexes API metadata while reusing a content-validated analysis cache at cachePath.
Relative cache paths resolve from opts.Root. An empty path behaves like Run.
When the active build cannot be fingerprinted safely, RunCached falls back to a full run without persisting state.

### Auth Middleware

#### <a id="middleware-basicauth"></a>middleware.BasicAuth

BasicAuth returns basic auth middleware.

```go
router := echoweb.New().Router()

router.Use(middleware.BasicAuth(func(user, pass string, c web.Context) (bool, error) {
	return user == "demo" && pass == "secret", nil
}))

router.GET("/admin", func(c web.Context) error {
	return c.Text(200, "welcome")
})
```

#### <a id="middleware-basicauthwithconfig"></a>middleware.BasicAuthWithConfig

BasicAuthWithConfig returns basic auth middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.BasicAuthWithConfig(middleware.BasicAuthConfig{
	Realm: "Admin",
	Validator: func(user, pass string, c web.Context) (bool, error) {
		return user == "demo" && pass == "secret", nil
	},
}))

router.GET("/admin", func(c web.Context) error {
	return c.Text(200, "welcome")
})
```

#### <a id="middleware-csrf"></a>middleware.CSRF

CSRF enables token-based CSRF protection.

```go
router := echoweb.New().Router()
router.Use(middleware.CSRF())

router.POST("/settings", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-csrfwithconfig"></a>middleware.CSRFWithConfig

CSRFWithConfig enables token-based CSRF protection with config.

```go
router := echoweb.New().Router()

router.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
	CookieName:  "_csrf",
	TokenLookup: "header:X-CSRF-Token",
}))

router.POST("/settings", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-createextractors"></a>middleware.CreateExtractors

CreateExtractors creates extractors from a lookup definition.

```go
extractors, err := middleware.CreateExtractors("header:X-API-Key,query:token")
fmt.Println(err == nil, len(extractors))
// true 2
```

#### <a id="middleware-keyauth"></a>middleware.KeyAuth

KeyAuth returns key auth middleware.

```go
router := echoweb.New().Router()

router.Use(middleware.KeyAuth(func(key string, c web.Context) (bool, error) {
	return key == "demo-key", nil
}))

router.GET("/api/reports", func(c web.Context) error {
	return c.JSON(200, map[string]any{"ready": true})
})
```

#### <a id="middleware-keyauthwithconfig"></a>middleware.KeyAuthWithConfig

KeyAuthWithConfig returns key auth middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.KeyAuthWithConfig(middleware.KeyAuthConfig{
	KeyLookup: "query:api_key",
	Validator: func(key string, c web.Context) (bool, error) {
		return key == "demo-key", nil
	},
}))

router.GET("/api/reports", func(c web.Context) error {
	return c.JSON(200, map[string]any{"ready": true})
})
```

### Compression Middleware

#### <a id="middleware-compress"></a>middleware.Compress

Compress enables gzip response compression for clients that support it.

```go
router := echoweb.New().Router()
router.Use(middleware.Compress())

router.GET("/reports", func(c web.Context) error {
	return c.Text(200, "large report response")
})
```

#### <a id="middleware-decompress"></a>middleware.Decompress

Decompress inflates gzip-encoded request bodies before handlers read them.

```go
router := echoweb.New().Router()
router.Use(middleware.Decompress())

router.POST("/ingest", func(c web.Context) error {
	data, _ := io.ReadAll(c.Request().Body)
	return c.JSON(200, map[string]int{"bytes": len(data)})
})
```

#### <a id="middleware-decompresswithconfig"></a>middleware.DecompressWithConfig

DecompressWithConfig inflates gzip-encoded request bodies with custom options.

```go
router := echoweb.New().Router()

router.Use(middleware.DecompressWithConfig(middleware.DecompressConfig{
	Skipper: func(c web.Context) bool {
		return c.Path() == "/webhooks/raw"
	},
}))

router.POST("/ingest", func(c web.Context) error {
	return c.NoContent(202)
})
```

#### <a id="middleware-gzip"></a>middleware.Gzip

Gzip enables gzip response compression for clients that support it.

```go
router := echoweb.New().Router()

router.GET("/feed", func(c web.Context) error {
	return c.Text(200, "large feed response")
}, middleware.Gzip())
```

#### <a id="middleware-gzipwithconfig"></a>middleware.GzipWithConfig

GzipWithConfig enables gzip response compression with custom options.

```go
router := echoweb.New().Router()

router.Use(middleware.GzipWithConfig(middleware.GzipConfig{
	MinLength: 1024,
}))
```

### Method Override Middleware

#### <a id="middleware-methodfromform"></a>middleware.MethodFromForm

MethodFromForm gets an override method from a form field.

```go
router := echoweb.New().Router()

router.Pre(middleware.MethodOverrideWithConfig(middleware.MethodOverrideConfig{
	Getter: middleware.MethodFromForm("_method"),
}))
```

#### <a id="middleware-methodfromheader"></a>middleware.MethodFromHeader

MethodFromHeader gets an override method from a request header.

```go
router := echoweb.New().Router()

router.Pre(middleware.MethodOverrideWithConfig(middleware.MethodOverrideConfig{
	Getter: middleware.MethodFromHeader("X-HTTP-Method-Override"),
}))
```

#### <a id="middleware-methodfromquery"></a>middleware.MethodFromQuery

MethodFromQuery gets an override method from a query parameter.

```go
router := echoweb.New().Router()

router.Pre(middleware.MethodOverrideWithConfig(middleware.MethodOverrideConfig{
	Getter: middleware.MethodFromQuery("_method"),
}))
```

#### <a id="middleware-methodoverride"></a>middleware.MethodOverride

MethodOverride returns method override middleware.

```go
router := echoweb.New().Router()
router.Pre(middleware.MethodOverride())

router.PATCH("/articles/:id", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-methodoverridewithconfig"></a>middleware.MethodOverrideWithConfig

MethodOverrideWithConfig returns method override middleware with config.

```go
router := echoweb.New().Router()

router.Pre(middleware.MethodOverrideWithConfig(middleware.MethodOverrideConfig{
	Getter: middleware.MethodFromQuery("_method"),
}))

router.DELETE("/articles/:id", func(c web.Context) error {
	return c.NoContent(204)
})
```

### Path Rewriting Middleware

#### <a id="middleware-addtrailingslash"></a>middleware.AddTrailingSlash

AddTrailingSlash adds a trailing slash to the request path.

```go
router := echoweb.New().Router()
router.Pre(middleware.AddTrailingSlash())

router.GET("/docs/", func(c web.Context) error {
	return c.Text(200, "docs")
})
```

#### <a id="middleware-addtrailingslashwithconfig"></a>middleware.AddTrailingSlashWithConfig

AddTrailingSlashWithConfig returns trailing-slash middleware with config.

```go
router := echoweb.New().Router()

router.Pre(middleware.AddTrailingSlashWithConfig(middleware.TrailingSlashConfig{
	RedirectCode: 308,
}))

router.GET("/docs/", func(c web.Context) error {
	return c.Text(200, "docs")
})
```

#### <a id="middleware-removetrailingslash"></a>middleware.RemoveTrailingSlash

RemoveTrailingSlash removes the trailing slash from the request path.

```go
router := echoweb.New().Router()
router.Pre(middleware.RemoveTrailingSlash())

router.GET("/docs", func(c web.Context) error {
	return c.Text(200, "docs")
})
```

#### <a id="middleware-removetrailingslashwithconfig"></a>middleware.RemoveTrailingSlashWithConfig

RemoveTrailingSlashWithConfig returns remove-trailing-slash middleware with config.

```go
router := echoweb.New().Router()

router.Pre(middleware.RemoveTrailingSlashWithConfig(middleware.TrailingSlashConfig{
	RedirectCode: 308,
}))

router.GET("/docs", func(c web.Context) error {
	return c.Text(200, "docs")
})
```

#### <a id="middleware-rewrite"></a>middleware.Rewrite

Rewrite rewrites the request path using wildcard rules.

```go
router := echoweb.New().Router()

router.Pre(middleware.Rewrite(map[string]string{
	"/old/*": "/new/$1",
}))

router.GET("/new/:name", func(c web.Context) error {
	return c.Text(200, c.Param("name"))
})
```

#### <a id="middleware-rewritewithconfig"></a>middleware.RewriteWithConfig

RewriteWithConfig rewrites the request path using wildcard and regex rules.

```go
router := echoweb.New().Router()

router.Pre(middleware.RewriteWithConfig(middleware.RewriteConfig{
	Rules: map[string]string{"/old/*": "/v2/$1"},
}))

router.GET("/v2/:name", func(c web.Context) error {
	return c.Text(200, c.Param("name"))
})
```

### Payloads Middleware

#### <a id="middleware-bodydump"></a>middleware.BodyDump

BodyDump captures request and response payloads.

```go
router := echoweb.New().Router()

router.Use(middleware.BodyDump(func(c web.Context, reqBody, resBody []byte) {
	log.Printf("%s %s -> %d bytes", c.Method(), c.URI(), len(resBody))
	// POST /webhooks -> 16 bytes
}))

router.POST("/webhooks", func(c web.Context) error {
	return c.JSON(202, map[string]any{"queued": true})
})
```

#### <a id="middleware-bodydumpwithconfig"></a>middleware.BodyDumpWithConfig

BodyDumpWithConfig captures request and response payloads with config.

```go
router := echoweb.New().Router()

router.Use(middleware.BodyDumpWithConfig(middleware.BodyDumpConfig{
	Skipper: func(c web.Context) bool {
		return c.Path() == "/healthz"
	},
	Handler: func(c web.Context, reqBody, resBody []byte) {
		log.Printf("%s %s -> %d bytes", c.Method(), c.URI(), len(resBody))
		// POST /webhooks -> 16 bytes
	},
}))
```

#### <a id="middleware-bodylimit"></a>middleware.BodyLimit

BodyLimit returns middleware that limits request body size.

```go
router := echoweb.New().Router()
router.Use(middleware.BodyLimit("2MB"))

router.POST("/uploads", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-bodylimitwithconfig"></a>middleware.BodyLimitWithConfig

BodyLimitWithConfig returns body limit middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
	Limit: "10MB",
}))

router.POST("/imports", func(c web.Context) error {
	return c.NoContent(202)
})
```

#### <a id="middleware-errorbodydump"></a>middleware.ErrorBodyDump

ErrorBodyDump captures response bodies for non-2xx and non-3xx responses.

```go
router := echoweb.New().Router()

router.Use(middleware.ErrorBodyDump(func(c web.Context, status int, body []byte) {
	log.Printf("%s %s failed with %d", c.Method(), c.URI(), status)
	// GET /reports/42 failed with 404
}))

router.GET("/reports/:id", func(c web.Context) error {
	return c.Text(404, "report not found")
})
```

#### <a id="middleware-errorbodydumpwithconfig"></a>middleware.ErrorBodyDumpWithConfig

ErrorBodyDumpWithConfig captures response bodies for non-success responses with config.

```go
router := echoweb.New().Router()

router.Use(middleware.ErrorBodyDumpWithConfig(middleware.ErrorBodyDumpConfig{
	Skipper: func(c web.Context) bool {
		return c.Path() == "/healthz"
	},
	Handler: func(c web.Context, status int, body []byte) {
		log.Printf("%s %s failed with %d", c.Method(), c.URI(), status)
		// GET /reports/42 failed with 404
	},
}))
```

### Proxying Middleware

#### <a id="middleware-newrandombalancer"></a>middleware.NewRandomBalancer

NewRandomBalancer creates a random proxy balancer.

```go
target, _ := url.Parse("http://localhost:8080")
balancer := middleware.NewRandomBalancer([]*middleware.ProxyTarget{{URL: target}})
fmt.Println(balancer.Next(nil).URL.Host)
// localhost:8080
```

#### <a id="middleware-newroundrobinbalancer"></a>middleware.NewRoundRobinBalancer

NewRoundRobinBalancer creates a round-robin proxy balancer.

```go
target, _ := url.Parse("http://localhost:8080")
balancer := middleware.NewRoundRobinBalancer([]*middleware.ProxyTarget{{URL: target}})
fmt.Println(balancer.Next(nil).URL.Host)
// localhost:8080
```

#### <a id="middleware-proxy"></a>middleware.Proxy

Proxy creates a proxy middleware.

```go
target, _ := url.Parse("http://localhost:8080")
balancer := middleware.NewRandomBalancer([]*middleware.ProxyTarget{{URL: target}})

router := echoweb.New().Router()
router.Use(middleware.Proxy(balancer))
```

#### <a id="middleware-proxywithconfig"></a>middleware.ProxyWithConfig

ProxyWithConfig creates a proxy middleware with config.

```go
target, _ := url.Parse("http://localhost:8080")
balancer := middleware.NewRoundRobinBalancer([]*middleware.ProxyTarget{{URL: target}})

router := echoweb.New().Router()

router.Use(middleware.ProxyWithConfig(middleware.ProxyConfig{
	Balancer: balancer,
	Rewrite: map[string]string{
		"/api/*": "/$1",
	},
}))
```

### Rate Limiting Middleware

#### <a id="middleware-newratelimitermemorystore"></a>middleware.NewRateLimiterMemoryStore

NewRateLimiterMemoryStore creates an in-memory rate limiter store.

```go
store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))
allowed1, _ := store.Allow("192.0.2.1")
allowed2, _ := store.Allow("192.0.2.1")
fmt.Println(allowed1, allowed2)
// true false
```

#### <a id="middleware-newratelimitermemorystorewithconfig"></a>middleware.NewRateLimiterMemoryStoreWithConfig

NewRateLimiterMemoryStoreWithConfig creates an in-memory rate limiter store with config.

```go
store := middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{Rate: rate.Every(time.Second)})
allowed, _ := store.Allow("192.0.2.1")
fmt.Println(allowed)
// true
```

#### <a id="middleware-ratelimiter"></a>middleware.RateLimiter

RateLimiter creates a rate limiting middleware.

```go
store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))

router := echoweb.New().Router()
router.Use(middleware.RateLimiter(store))

router.POST("/api/messages", func(c web.Context) error {
	return c.NoContent(202)
})
```

#### <a id="middleware-ratelimitermemorystore-allow"></a>middleware.RateLimiterMemoryStore.Allow

Allow checks whether the given identifier is allowed through.

```go
store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))
allowed, err := store.Allow("127.0.0.1")
fmt.Println(err == nil, allowed)
// true true
```

#### <a id="middleware-ratelimiterwithconfig"></a>middleware.RateLimiterWithConfig

RateLimiterWithConfig creates a rate limiting middleware with config.

```go
store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))

router := echoweb.New().Router()

router.Use(middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
	Store: store,
	IdentifierExtractor: func(c web.Context) (string, error) {
		return c.Header("X-Account-ID"), nil
	},
}))
```

### Redirects Middleware

#### <a id="middleware-httpsnonwwwredirect"></a>middleware.HTTPSNonWWWRedirect

HTTPSNonWWWRedirect redirects to https without www.

```go
router := echoweb.New().Router()
router.Use(middleware.HTTPSNonWWWRedirect())
```

#### <a id="middleware-httpsnonwwwredirectwithconfig"></a>middleware.HTTPSNonWWWRedirectWithConfig

HTTPSNonWWWRedirectWithConfig returns HTTPS non-WWW redirect middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.HTTPSNonWWWRedirectWithConfig(middleware.RedirectConfig{
	Code: 307,
}))
```

#### <a id="middleware-httpsredirect"></a>middleware.HTTPSRedirect

HTTPSRedirect redirects http requests to https.

```go
router := echoweb.New().Router()
router.Use(middleware.HTTPSRedirect())

router.GET("/docs", func(c web.Context) error {
	return c.Text(200, "docs")
})
```

#### <a id="middleware-httpsredirectwithconfig"></a>middleware.HTTPSRedirectWithConfig

HTTPSRedirectWithConfig returns HTTPS redirect middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.HTTPSRedirectWithConfig(middleware.RedirectConfig{
	Code: 307,
}))
```

#### <a id="middleware-httpswwwredirect"></a>middleware.HTTPSWWWRedirect

HTTPSWWWRedirect redirects to https + www.

```go
router := echoweb.New().Router()
router.Use(middleware.HTTPSWWWRedirect())
```

#### <a id="middleware-httpswwwredirectwithconfig"></a>middleware.HTTPSWWWRedirectWithConfig

HTTPSWWWRedirectWithConfig returns HTTPS+WWW redirect middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.HTTPSWWWRedirectWithConfig(middleware.RedirectConfig{
	Code: 307,
}))
```

#### <a id="middleware-nonwwwredirect"></a>middleware.NonWWWRedirect

NonWWWRedirect redirects to the non-www host.

```go
router := echoweb.New().Router()
router.Use(middleware.NonWWWRedirect())
```

#### <a id="middleware-nonwwwredirectwithconfig"></a>middleware.NonWWWRedirectWithConfig

NonWWWRedirectWithConfig returns non-WWW redirect middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.NonWWWRedirectWithConfig(middleware.RedirectConfig{
	Code: 307,
}))
```

#### <a id="middleware-wwwredirect"></a>middleware.WWWRedirect

WWWRedirect redirects to the www host.

```go
router := echoweb.New().Router()
router.Use(middleware.WWWRedirect())
```

#### <a id="middleware-wwwredirectwithconfig"></a>middleware.WWWRedirectWithConfig

WWWRedirectWithConfig returns WWW redirect middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.WWWRedirectWithConfig(middleware.RedirectConfig{
	Code: 307,
}))
```

### Reliability Middleware

#### <a id="middleware-recover"></a>middleware.Recover

Recover returns middleware that recovers panics from the handler chain.

```go
router := echoweb.New().Router()
router.Use(middleware.Recover())

router.GET("/panic", func(c web.Context) error {
	panic("boom")
})
```

#### <a id="middleware-recoverwithconfig"></a>middleware.RecoverWithConfig

RecoverWithConfig returns recover middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{
	DisableStack: true,
	HandleError: func(c web.Context, err error, stack []byte) error {
		return c.JSON(500, map[string]any{"error": "internal server error"})
	},
}))
```

### Request Lifecycle Middleware

#### <a id="middleware-contexttimeout"></a>middleware.ContextTimeout

ContextTimeout sets a timeout on the request context.

```go
router := echoweb.New().Router()
router.Use(middleware.ContextTimeout(2 * time.Second))

router.GET("/reports", func(c web.Context) error {
	return c.JSON(200, map[string]any{"ready": true})
})
```

#### <a id="middleware-contexttimeoutwithconfig"></a>middleware.ContextTimeoutWithConfig

ContextTimeoutWithConfig sets a timeout on the request context with config.

```go
router := echoweb.New().Router()

router.Use(middleware.ContextTimeoutWithConfig(middleware.ContextTimeoutConfig{
	Timeout: time.Second,
}))
```

#### <a id="middleware-defaultskipper"></a>middleware.DefaultSkipper

DefaultSkipper always runs the middleware.

```go
fmt.Println(middleware.DefaultSkipper(nil))
// false
```

#### <a id="middleware-requestid"></a>middleware.RequestID

RequestID returns middleware that sets a request id header and context value.

```go
router := echoweb.New().Router()
router.Use(middleware.RequestID())

router.GET("/healthz", func(c web.Context) error {
	return c.JSON(200, map[string]any{
		"request_id": c.Get("request_id"),
	})
})
```

#### <a id="middleware-requestidwithconfig"></a>middleware.RequestIDWithConfig

RequestIDWithConfig returns RequestID middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig{
	TargetHeader: "X-Correlation-ID",
	ContextKey:   "correlation_id",
}))
```

#### <a id="middleware-requestloggerwithconfig"></a>middleware.RequestLoggerWithConfig

RequestLoggerWithConfig returns request logger middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
	LogValuesFunc: func(c web.Context, values middleware.RequestLoggerValues) error {
		log.Printf("%s %s %d %s", values.Method, values.URI, values.Status, values.Latency)
		// GET /users/42 204 125µs
		return nil
	},
}))

router.GET("/users/:id", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-timeout"></a>middleware.Timeout

Timeout returns a response-timeout middleware.

```go
router := echoweb.New().Router()
router.Use(middleware.Timeout())

router.GET("/healthz", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-timeoutwithconfig"></a>middleware.TimeoutWithConfig

TimeoutWithConfig returns a response-timeout middleware with config.
Timed work may run on an isolated native adapter context. With the Echo adapter,
native echo.Context.Set and echo.Context.Get values do not cross that timeout
detachment boundary because sharing Echo's pooled store would permit post-timeout
request races. Store middleware values that must cross the boundary with
web.Context.Set and web.Context.Get instead.

```go
router := echoweb.New().Router()

router.Use(middleware.TimeoutWithConfig(middleware.TimeoutConfig{
	Timeout:      time.Second,
	ErrorMessage: "request timed out",
}))
```

### Security Middleware

#### <a id="middleware-cors"></a>middleware.CORS

CORS returns Cross-Origin Resource Sharing middleware.

```go
router := echoweb.New().Router()
router.Use(middleware.CORS())

router.GET("/api/healthz", func(c web.Context) error {
	return c.JSON(200, map[string]any{"ok": true})
})
```

#### <a id="middleware-corswithconfig"></a>middleware.CORSWithConfig

CORSWithConfig returns CORS middleware with config.

```go
router := echoweb.New().Router()

router.Use(middleware.CORSWithConfig(middleware.CORSConfig{
	AllowOrigins: []string{"https://app.example.com"},
	AllowMethods: []string{"GET", "POST", "PATCH"},
}))

router.GET("/api/healthz", func(c web.Context) error {
	return c.JSON(200, map[string]any{"ok": true})
})
```

#### <a id="middleware-secure"></a>middleware.Secure

Secure sets security-oriented response headers.

```go
router := echoweb.New().Router()
router.Use(middleware.Secure())

router.GET("/", func(c web.Context) error {
	return c.Text(200, "home")
})
```

#### <a id="middleware-securewithconfig"></a>middleware.SecureWithConfig

SecureWithConfig sets security-oriented response headers with config.

```go
router := echoweb.New().Router()

router.Use(middleware.SecureWithConfig(middleware.SecureConfig{
	ReferrerPolicy:        "same-origin",
	ContentSecurityPolicy: "default-src 'self'",
}))
```

### Static Files Middleware

#### <a id="middleware-static"></a>middleware.Static

Static serves static content from the provided root.

```go
router := echoweb.New().Router()
router.Use(middleware.Static("public"))

router.GET("/healthz", func(c web.Context) error {
	return c.NoContent(204)
})
```

#### <a id="middleware-staticwithconfig"></a>middleware.StaticWithConfig

StaticWithConfig serves static content using config.

```go
router := echoweb.New().Router()

router.Use(middleware.StaticWithConfig(middleware.StaticConfig{
	Root:  "public",
	HTML5: true,
}))
```

### Prometheus

#### <a id="webprometheus-default"></a>webprometheus.Default

Default returns the package-level Prometheus metrics instance.

```go
fmt.Println(webprometheus.Default() == webprometheus.Default())
// true
```

#### <a id="webprometheus-handler"></a>webprometheus.Handler

Handler returns the package-level Prometheus scrape handler.

```go
registry := prometheus.NewRegistry()
counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "demo_total", Help: "demo counter"})
registry.MustRegister(counter)
counter.Inc()
metrics, _ := webprometheus.New(webprometheus.Config{Registerer: prometheus.NewRegistry(), Gatherer: registry})
recorder := httptest.NewRecorder()
ctx := webtest.NewContext(httptest.NewRequest(http.MethodGet, "/metrics", nil), recorder, "/metrics", nil)
_ = metrics.Handler()(ctx)
fmt.Println(strings.Contains(recorder.Body.String(), "demo_total"))
// true
```

#### <a id="webprometheus-metrics-handler"></a>webprometheus.Metrics.Handler

Handler exposes the configured Prometheus metrics as a web.Handler.

```go
registry := prometheus.NewRegistry()
counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "demo_total", Help: "demo counter"})
registry.MustRegister(counter)
counter.Inc()
metrics, _ := webprometheus.New(webprometheus.Config{Registerer: prometheus.NewRegistry(), Gatherer: registry})
recorder := httptest.NewRecorder()
ctx := webtest.NewContext(httptest.NewRequest(http.MethodGet, "/metrics", nil), recorder, "/metrics", nil)
_ = metrics.Handler()(ctx)
fmt.Println(strings.Contains(recorder.Body.String(), "demo_total"))
// true
```

#### <a id="webprometheus-metrics-middleware"></a>webprometheus.Metrics.Middleware

Middleware records Prometheus metrics for each request.

```go
registry := prometheus.NewRegistry()
metrics, _ := webprometheus.New(webprometheus.Config{Registerer: registry, Gatherer: registry, Namespace: "example"})
handler := metrics.Middleware()(func(c web.Context) error { return c.NoContent(http.StatusNoContent) })
ctx := webtest.NewContext(httptest.NewRequest(http.MethodGet, "/healthz", nil), nil, "/healthz", nil)
_ = handler(ctx)
out := &bytes.Buffer{}
_ = webprometheus.WriteGatheredMetrics(out, registry)
fmt.Println(strings.Contains(out.String(), "example_requests_total"))
// true
```

#### <a id="webprometheus-middleware"></a>webprometheus.Middleware

Middleware returns the package-level Prometheus middleware.

```go
registry := prometheus.NewRegistry()
metrics, _ := webprometheus.New(webprometheus.Config{Registerer: registry, Gatherer: registry, Namespace: "example"})
handler := metrics.Middleware()(func(c web.Context) error { return c.NoContent(http.StatusNoContent) })
ctx := webtest.NewContext(httptest.NewRequest(http.MethodGet, "/healthz", nil), nil, "/healthz", nil)
_ = handler(ctx)
out := &bytes.Buffer{}
_ = webprometheus.WriteGatheredMetrics(out, registry)
fmt.Println(strings.Contains(out.String(), "example_requests_total"))
// true
```

#### <a id="webprometheus-mustnew"></a>webprometheus.MustNew

MustNew creates a Metrics instance and panics on registration errors.

```go
metrics := webprometheus.MustNew(webprometheus.Config{Registerer: prometheus.NewRegistry(), Gatherer: prometheus.NewRegistry()})
fmt.Println(metrics != nil)
// true
```

#### <a id="webprometheus-new"></a>webprometheus.New

New creates a Metrics instance backed by Prometheus collectors.

```go
metrics, err := webprometheus.New(webprometheus.Config{Namespace: "app"})
_ = metrics
fmt.Println(err == nil)
// true
```

#### <a id="webprometheus-runpushgatewaygatherer"></a>webprometheus.RunPushGatewayGatherer

RunPushGatewayGatherer starts pushing collected metrics until the context finishes.

```go
err := webprometheus.RunPushGatewayGatherer(context.Background(), webprometheus.PushGatewayConfig{})
fmt.Println(err != nil)
// true
```

#### <a id="webprometheus-writegatheredmetrics"></a>webprometheus.WriteGatheredMetrics

WriteGatheredMetrics gathers collected metrics and writes them to the given writer.

```go
var buf bytes.Buffer
err := webprometheus.WriteGatheredMetrics(&buf, prometheus.NewRegistry())
fmt.Println(err == nil)
// true
```

### Request parameters

#### <a id="paramint64"></a>ParamInt64

ParamInt64 reads a signed decimal path parameter. Return the error from the handler
to send HTTP 400 for a missing, malformed or overflowing value.

```go
req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
ctx := webtest.NewContext(req, nil, "/users/:id", webtest.PathParams{"id": "42"})
value, err := web.ParamInt64(ctx, "id")

if err != nil {
    panic(err)
}

fmt.Println(value)
// 42
```

#### <a id="querybool"></a>QueryBool

QueryBool reads a boolean using strconv.ParseBool. Only an absent key uses fallback.
Empty, repeated or invalid values return an HTTP 400 error.

```go
req := httptest.NewRequest(http.MethodGet, "/posts?active=false", nil)
ctx := webtest.NewContext(req, nil, "/posts", nil)
value, err := web.QueryBool(ctx, "active", true)

if err != nil {
    panic(err)
}

fmt.Println(value)
// false
```

#### <a id="queryint"></a>QueryInt

QueryInt reads a decimal integer. Only an absent key uses fallback.
Empty, repeated or invalid values return an HTTP 400 error.

```go
req := httptest.NewRequest(http.MethodGet, "/posts?page=0", nil)
ctx := webtest.NewContext(req, nil, "/posts", nil)
value, err := web.QueryInt(ctx, "page", 1)

if err != nil {
    panic(err)
}

fmt.Println(value)
// 0
```

### Route Reporting

#### <a id="buildrouteentries"></a>BuildRouteEntries

BuildRouteEntries builds a sorted slice of route entries from registered groups and extra entries.

```go
entries := web.BuildRouteEntries([]web.RouteGroup{
	web.NewRouteGroup("/api", []web.Route{
		web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }),
	}),
})
fmt.Println(entries[0].Path, entries[0].Methods[0])
// /api/healthz GET
```

#### <a id="renderroutetable"></a>RenderRouteTable

RenderRouteTable renders a route table using simple ASCII borders and ANSI colors.

```go
table := web.RenderRouteTable([]web.RouteEntry{{
	Path:    "/api/healthz",
	Handler: "monitoring.Healthz",
	Methods: []string{"GET"},
}})
fmt.Println(strings.Contains(table, "/api/healthz"))
// true
```

### Routing

#### <a id="mountrouter"></a>MountRouter

MountRouter applies mount-style router configuration in declaration order.

```go
adapter := echoweb.New()

err := web.MountRouter(adapter.Router(), []web.RouterMount{
	func(r web.Router) error {
		r.GET("/healthz", func(c web.Context) error { return nil })
		return nil
	},
})

fmt.Println(err == nil)
// true
```

#### <a id="newroute"></a>NewRoute

NewRoute creates a new route using the app-facing web handler contract directly.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error {
	return c.NoContent(http.StatusOK)
})

fmt.Println(route.Method(), route.Path())
// GET /healthz
```

#### <a id="newroutegroup"></a>NewRouteGroup

NewRouteGroup wraps routes and their accompanied web middleware.

```go
group := web.NewRouteGroup("/api", []web.Route{
	web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }),
})

fmt.Println(group.RoutePrefix(), len(group.Routes()))
// /api 1
```

#### <a id="newwebsocketroute"></a>NewWebSocketRoute

NewWebSocketRoute creates a websocket route using the app-facing websocket handler contract.

```go
route := web.NewWebSocketRoute("/ws", func(c web.Context, conn web.WebSocketConn) error {
	return nil
})

fmt.Println(route.IsWebSocket())
// true
```

#### <a id="registerroutes"></a>RegisterRoutes

RegisterRoutes registers route groups onto a router.

```go
adapter := echoweb.New()

groups := []web.RouteGroup{
	web.NewRouteGroup("/api", []web.Route{
		web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }),
	}),
}

err := web.RegisterRoutes(adapter.Router(), groups)
fmt.Println(err == nil)
// true
```

#### <a id="route-handler"></a>Route.Handler

Handler returns the route handler.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error {
	return c.NoContent(http.StatusCreated)
})

ctx := webtest.NewContext(nil, nil, "/healthz", nil)
_ = route.Handler()(ctx)
fmt.Println(ctx.StatusCode())
// 201
```

#### <a id="route-handlername"></a>Route.HandlerName

HandlerName returns the original handler name for route reporting.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil })
fmt.Println(route.HandlerName() != "")
// true
```

#### <a id="route-iswebsocket"></a>Route.IsWebSocket

IsWebSocket reports whether this route upgrades to a websocket connection.

```go
route := web.NewWebSocketRoute("/ws", func(c web.Context, conn web.WebSocketConn) error { return nil })
fmt.Println(route.IsWebSocket())
// true
```

#### <a id="route-method"></a>Route.Method

Method returns the HTTP method.

```go
route := web.NewRoute(http.MethodPost, "/users", func(c web.Context) error { return nil })
fmt.Println(route.Method())
// POST
```

#### <a id="route-middlewarenames"></a>Route.MiddlewareNames

MiddlewareNames returns original middleware names for route reporting.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }).WithMiddlewareNames("auth")
fmt.Println(route.MiddlewareNames()[0])
// auth
```

#### <a id="route-middlewares"></a>Route.Middlewares

Middlewares returns the route middleware slice.

```go
route := web.NewRoute(

http.MethodGet,
"/healthz",
func(c web.Context) error { return nil },
func(next web.Handler) web.Handler { return next },

)
fmt.Println(len(route.Middlewares()))
// 1
```

#### <a id="route-path"></a>Route.Path

Path returns the path of the route.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil })
fmt.Println(route.Path())
// /healthz
```

#### <a id="route-websockethandler"></a>Route.WebSocketHandler

WebSocketHandler returns the websocket route handler.

```go
route := web.NewWebSocketRoute("/ws", func(c web.Context, conn web.WebSocketConn) error {
	c.Set("ready", true)
	return nil
})

ctx := webtest.NewContext(nil, nil, "/ws", nil)
err := route.WebSocketHandler()(ctx, nil)
fmt.Println(err == nil, ctx.Get("ready"))
// true true
```

#### <a id="route-withmiddlewarenames"></a>Route.WithMiddlewareNames

WithMiddlewareNames attaches reporting-only middleware names to the route.

```go
route := web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }).WithMiddlewareNames("auth", "trace")
fmt.Println(len(route.MiddlewareNames()))
// 2
```

#### <a id="routegroup-middlewarenames"></a>RouteGroup.MiddlewareNames

MiddlewareNames returns original middleware names for route reporting.

```go
group := web.NewRouteGroup("/api", nil).WithMiddlewareNames("auth")
fmt.Println(group.MiddlewareNames()[0])
// auth
```

#### <a id="routegroup-middlewares"></a>RouteGroup.Middlewares

Middlewares returns the middleware slice for the group.

```go
group := web.NewRouteGroup("/api", nil, func(next web.Handler) web.Handler { return next })
fmt.Println(len(group.Middlewares()))
// 1
```

#### <a id="routegroup-routeprefix"></a>RouteGroup.RoutePrefix

RoutePrefix returns the group prefix.

```go
group := web.NewRouteGroup("/api", nil)
fmt.Println(group.RoutePrefix())
// /api
```

#### <a id="routegroup-routes"></a>RouteGroup.Routes

Routes returns the routes in the group.

```go
group := web.NewRouteGroup("/api", []web.Route{
	web.NewRoute(http.MethodGet, "/healthz", func(c web.Context) error { return nil }),
})

fmt.Println(len(group.Routes()))
// 1
```

#### <a id="routegroup-withmiddlewarenames"></a>RouteGroup.WithMiddlewareNames

WithMiddlewareNames attaches reporting-only middleware names to the group.

```go
group := web.NewRouteGroup("/api", nil).WithMiddlewareNames("auth", "trace")
fmt.Println(len(group.MiddlewareNames()))
// 2
```

### Testing

#### <a id="webtest-client-do"></a>webtest.Client.Do

Do runs a custom request with its original context and headers.
Like an HTTP server, Do closes the request body when the handler returns.

#### <a id="webtest-client-get"></a>webtest.Client.Get

Get sends a GET through the handler without opening a network connection.

#### <a id="webtest-client-postjson"></a>webtest.Client.PostJSON

PostJSON encodes body as JSON and sets the request content type.

#### <a id="webtest-newclient"></a>webtest.NewClient

NewClient binds requests to the lifetime of the test. The client does not follow redirects or retain cookies.

#### <a id="webtest-newcontext"></a>webtest.NewContext

NewContext creates a new test context around the provided request/recorder pair.

```go
req := httptest.NewRequest(http.MethodGet, "/users/42?expand=roles", nil)
ctx := webtest.NewContext(req, nil, "/users/:id", webtest.PathParams{"id": "42"})
fmt.Println(ctx.Param("id"), ctx.Query("expand"))
// 42 roles
```

#### <a id="webtest-newopenapicontract"></a>webtest.NewOpenAPIContract

NewOpenAPIContract loads and validates a self-contained OpenAPI JSON or YAML document.
The returned contract can be reused across tests.

#### <a id="webtest-openapicontract-validateresponse"></a>webtest.OpenAPIContract.ValidateResponse

ValidateResponse checks the documented status, headers, media type, and body schema.
Pass the request that produced the response, using a server URL from the document when one is declared.
HEAD and 304 responses are checked for status and headers. When validation reads a body successfully,
it closes the original stream and replaces it with a readable copy. Pass a decoded body when you are
testing an encoded response. Each call requires its own response.

#### <a id="webtest-result-assertstatus"></a>webtest.Result.AssertStatus

AssertStatus stops the test before an unexpected error response can be decoded as success.

#### <a id="webtest-result-decodejson"></a>webtest.Result.DecodeJSON

DecodeJSON decodes a single JSON value into dst without consuming the recorded response.
<!-- api:embed:end -->

## Development

Use the repository targets to validate every module and refresh executable documentation:

```bash
make test
make vet
make generate
```
