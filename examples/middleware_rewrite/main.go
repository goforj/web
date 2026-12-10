package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Pre(middleware.Rewrite(map[string]string{
		"/old/*": "/new/$1",
	}))

	router.GET("/new/:name", func(c web.Context) error {
		return c.Text(200, c.Param("name"))
	})
}
