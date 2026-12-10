package main

import (
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"net/url"
)

func main() {
	target, _ := url.Parse("http://localhost:8080")
	balancer := middleware.NewRoundRobinBalancer([]*middleware.ProxyTarget{{URL: target}})

	router := echoweb.New().Router()

	router.Use(middleware.ProxyWithConfig(middleware.ProxyConfig{
		Balancer: balancer,
		Rewrite: map[string]string{
			"/api/*": "/$1",
		},
	}))
}
