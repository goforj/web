package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Pre(middleware.MethodOverride())

	router.PATCH("/articles/:id", func(c web.Context) error {
		return c.NoContent(204)
	})
}
