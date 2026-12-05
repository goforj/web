package main

import (
	"fmt"
	"github.com/goforj/web/middleware"
	"net/url"
)

func main() {
	target, _ := url.Parse("http://localhost:8080")
	balancer := middleware.NewRoundRobinBalancer([]*middleware.ProxyTarget{{URL: target}})
	fmt.Println(balancer.Next(nil).URL.Host)
	// localhost:8080
}
