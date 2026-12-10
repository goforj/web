package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.Recover())

	router.GET("/panic", func(c web.Context) error {
		panic("boom")
	})
}
