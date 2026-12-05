package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Pre(middleware.RewriteWithConfig(middleware.RewriteConfig{
		Rules: map[string]string{"/old/*": "/v2/$1"},
	}))

	router.GET("/v2/:name", func(c web.Context) error {
		return c.Text(200, c.Param("name"))
	})
}
