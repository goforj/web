package web

import (
	"context"
	"net/http"
)

// Context is the app-facing HTTP context contract.
//
// A Context belongs to one handler invocation. Its request, response, and
// key/value methods must not be called concurrently or retained after the
// handler returns. The Context method returns the cancellation-safe standard
// library context for work that needs to cross goroutine boundaries.
type Context interface {
	HTMX
	Context() context.Context
	Method() string
	Path() string
	URI() string
	Scheme() string
	Host() string
	Param(name string) string
	Query(name string) string
	Header(name string) string
	Cookie(name string) (*http.Cookie, error)
	RealIP() string
	Request() *http.Request
	SetRequest(request *http.Request)
	Response() Response
	ResponseWriter() http.ResponseWriter
	SetResponseWriter(writer http.ResponseWriter)
	Bind(target any) error
	Set(key string, value any)
	Get(key string) any
	AddHeader(name string, value string)
	SetHeader(name string, value string)
	SetCookie(cookie *http.Cookie)
	JSON(code int, payload any) error
	Blob(code int, contentType string, body []byte) error
	File(path string) error
	Text(code int, body string) error
	HTML(code int, body string) error
	NoContent(code int) error
	Redirect(code int, url string) error
	StatusCode() int
	Native() any
}

// HTMX exposes opt-in htmx request checks and full-page redirects.
// Request headers describe the desired representation and never establish identity.
type HTMX interface {
	// IsHTMX reports whether HX-Request is true, including boosted navigation.
	IsHTMX() bool
	// HTMXTarget returns the raw HX-Target element ID, or an empty string if absent.
	HTMXTarget() string
	// IsHTMXHistoryRestore reports whether the client requested a history restoration.
	IsHTMXHistoryRestore() bool
	// IsHTMXTarget matches a nonempty element ID for a fragment, excluding history restores.
	IsHTMXTarget(id string) bool
	// HTMXRedirect sends HX-Redirect and a 204 response for a full browser navigation.
	HTMXRedirect(location string) error
}

type contextSetter interface {
	SetContext(context.Context)
}

type rawRequester interface {
	RawRequest() *http.Request
}

// BindContext attaches ctx to the request-scoped web.Context without forcing
// callers to replace the underlying *http.Request when the adapter can carry
// an override more cheaply.
func BindContext(target Context, ctx context.Context) {
	if target == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if setter, ok := target.(contextSetter); ok {
		setter.SetContext(ctx)
		return
	}
	req := target.Request()
	if req == nil {
		return
	}
	target.SetRequest(req.WithContext(ctx))
}

// RawRequest returns the adapter's underlying request when available, without
// forcing a context-rebound clone. Callers should prefer Context() for scoped
// execution state and use RawRequest only when they need direct request body or
// header access.
func RawRequest(target Context) *http.Request {
	if target == nil {
		return nil
	}
	if requester, ok := target.(rawRequester); ok {
		return requester.RawRequest()
	}
	return target.Request()
}
