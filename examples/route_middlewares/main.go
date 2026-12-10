package main

import (
	"fmt"
	"goforj.dev/web"
	"net/http"
)

func main() {
	route := web.NewRoute(

		http.MethodGet,
		"/healthz",
		func(c web.Context) error { return nil },
		func(next web.Handler) web.Handler { return next },
	)
	fmt.Println(len(route.Middlewares()))
	// 1
}
