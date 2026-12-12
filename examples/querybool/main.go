package main

import (
	"fmt"
	"goforj.dev/web"
	"goforj.dev/web/webtest"
	"net/http"
	"net/http/httptest"
)

func main() {
	req := httptest.NewRequest(http.MethodGet, "/posts?active=false", nil)
	ctx := webtest.NewContext(req, nil, "/posts", nil)
	value, err := web.QueryBool(ctx, "active", true)

	if err != nil {
		panic(err)
	}

	fmt.Println(value)
	// false
}
