package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
		CookieName:  "_csrf",
		TokenLookup: "header:X-CSRF-Token",
	}))

	router.POST("/settings", func(c web.Context) error {
		return c.NoContent(204)
	})
}
