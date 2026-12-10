package main

import (
	"fmt"
	"goforj.dev/web"
)

func main() {
	group := web.NewRouteGroup("/api", nil).WithMiddlewareNames("auth", "trace")
	fmt.Println(len(group.MiddlewareNames()))
	// 2
}
