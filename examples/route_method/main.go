package main

import (
	"fmt"
	"goforj.dev/web"
	"net/http"
)

func main() {
	route := web.NewRoute(http.MethodPost, "/users", func(c web.Context) error { return nil })
	fmt.Println(route.Method())
	// POST
}
