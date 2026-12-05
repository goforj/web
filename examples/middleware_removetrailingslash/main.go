package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Pre(middleware.RemoveTrailingSlash())

	router.GET("/docs", func(c web.Context) error {
		return c.Text(200, "docs")
	})
}
