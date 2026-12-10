package main

import (
	"fmt"
	"goforj.dev/web"
)

func main() {
	group := web.NewRouteGroup("/api", nil)
	fmt.Println(group.RoutePrefix())
	// /api
}
