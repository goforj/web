package main

import (
	"fmt"
	"goforj.dev/web"
	"strings"
)

func main() {
	table := web.RenderRouteTable([]web.RouteEntry{{
		Path:    "/api/healthz",
		Handler: "monitoring.Healthz",
		Methods: []string{"GET"},
	}})
	fmt.Println(strings.Contains(table, "/api/healthz"))
	// true
}
