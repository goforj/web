package main

import (
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
	"net/url"
)

func main() {
	target, _ := url.Parse("http://localhost:8080")
	balancer := middleware.NewRandomBalancer([]*middleware.ProxyTarget{{URL: target}})

	router := echoweb.New().Router()
	router.Use(middleware.Proxy(balancer))
}
