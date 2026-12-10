package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Pre(middleware.AddTrailingSlashWithConfig(middleware.TrailingSlashConfig{
		RedirectCode: 308,
	}))

	router.GET("/docs/", func(c web.Context) error {
		return c.Text(200, "docs")
	})
}
