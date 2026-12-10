package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"io"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.Decompress())

	router.POST("/ingest", func(c web.Context) error {
		data, _ := io.ReadAll(c.Request().Body)
		return c.JSON(200, map[string]int{"bytes": len(data)})
	})
}
