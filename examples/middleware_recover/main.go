package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.Recover())

	router.GET("/panic", func(c web.Context) error {
		panic("boom")
	})
}
