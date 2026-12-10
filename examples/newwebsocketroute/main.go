package main

import (
	"fmt"
	"goforj.dev/web"
)

func main() {
	route := web.NewWebSocketRoute("/ws", func(c web.Context, conn web.WebSocketConn) error {
		return nil
	})

	fmt.Println(route.IsWebSocket())
	// true
}
