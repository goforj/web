package web

import (
	"net/http"
	"net/url"
	"strconv"
)

// ParamInt64 reads a signed decimal path parameter. Return the error from the handler
// to send HTTP 400 for a missing, malformed or overflowing value.
// @group Request parameters
// Example:
// req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
// ctx := webtest.NewContext(req, nil, "/users/:id", webtest.PathParams{"id": "42"})
// value, err := web.ParamInt64(ctx, "id")
//
//	if err != nil {
//	    panic(err)
//	}
//
// fmt.Println(value)
//
//	// 42
func ParamInt64(ctx Context, name string) (int64, error) {
	value, err := strconv.ParseInt(ctx.Param(name), 10, 64)
	if err != nil {
		return 0, invalidParameter(name, "integer", err)
	}
	return value, nil
}

// QueryInt reads a decimal integer. Only an absent key uses fallback.
// Empty, repeated or invalid values return an HTTP 400 error.
// @group Request parameters
// Example:
// req := httptest.NewRequest(http.MethodGet, "/posts?page=0", nil)
// ctx := webtest.NewContext(req, nil, "/posts", nil)
// value, err := web.QueryInt(ctx, "page", 1)
//
//	if err != nil {
//	    panic(err)
//	}
//
// fmt.Println(value)
//
//	// 0
func QueryInt(ctx Context, name string, fallback int) (int, error) {
	return queryValue(ctx, name, fallback, "integer", strconv.Atoi)
}

// QueryBool reads a boolean using strconv.ParseBool. Only an absent key uses fallback.
// Empty, repeated or invalid values return an HTTP 400 error.
// @group Request parameters
// Example:
// req := httptest.NewRequest(http.MethodGet, "/posts?active=false", nil)
// ctx := webtest.NewContext(req, nil, "/posts", nil)
// value, err := web.QueryBool(ctx, "active", true)
//
//	if err != nil {
//	    panic(err)
//	}
//
// fmt.Println(value)
//
//	// false
func QueryBool(ctx Context, name string, fallback bool) (bool, error) {
	return queryValue(ctx, name, fallback, "boolean", strconv.ParseBool)
}

// queryValue distinguishes omission from an explicit zero and rejects ambiguous scalar inputs.
func queryValue[T any](ctx Context, name string, fallback T, kind string, parse func(string) (T, error)) (T, error) {
	var zero T
	values, err := url.ParseQuery(ctx.Request().URL.RawQuery)
	if err != nil {
		return zero, &inputError{status: http.StatusBadRequest, code: "invalid_query", cause: err}
	}
	items, ok := values[name]
	if !ok {
		return fallback, nil
	}
	if len(items) != 1 {
		return zero, invalidParameter(name, "multiple_values", nil)
	}
	value, err := parse(items[0])
	if err != nil {
		return zero, invalidParameter(name, kind, err)
	}
	return value, nil
}

// invalidParameter keeps the raw value out of the HTTP response.
func invalidParameter(name, code string, cause error) error {
	return &inputError{status: http.StatusBadRequest, code: "invalid_parameter", fields: map[string]string{name: code}, cause: cause}
}
