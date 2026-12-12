package main

import (
	"fmt"
	"goforj.dev/web"
	"goforj.dev/web/webtest"
	"net/http"
	"net/http/httptest"
)

func main() {
	req := httptest.NewRequest(http.MethodGet, "/posts?page=0", nil)
	ctx := webtest.NewContext(req, nil, "/posts", nil)
	value, err := web.QueryInt(ctx, "page", 1)

	if err != nil {
		panic(err)
	}

	fmt.Println(value)
	// 0
}
