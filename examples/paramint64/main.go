package main

import (
	"fmt"
	"goforj.dev/web"
	"goforj.dev/web/webtest"
	"net/http"
	"net/http/httptest"
)

func main() {
	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	ctx := webtest.NewContext(req, nil, "/users/:id", webtest.PathParams{"id": "42"})
	value, err := web.ParamInt64(ctx, "id")

	if err != nil {
		panic(err)
	}

	fmt.Println(value)
	// 42
}
