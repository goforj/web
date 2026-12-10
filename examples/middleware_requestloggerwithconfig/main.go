package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"log"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogValuesFunc: func(c web.Context, values middleware.RequestLoggerValues) error {
			log.Printf("%s %s %d %s", values.Method, values.URI, values.Status, values.Latency)
			// GET /users/42 204 125µs
			return nil
		},
	}))

	router.GET("/users/:id", func(c web.Context) error {
		return c.NoContent(204)
	})
}
