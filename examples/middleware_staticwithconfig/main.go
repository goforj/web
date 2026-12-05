package main

import (
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.StaticWithConfig(middleware.StaticConfig{
		Root:  "public",
		HTML5: true,
	}))
}
