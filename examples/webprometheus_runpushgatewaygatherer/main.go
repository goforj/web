package main

import (
	"context"
	"fmt"
	"goforj.dev/web/webprometheus"
)

func main() {
	err := webprometheus.RunPushGatewayGatherer(context.Background(), webprometheus.PushGatewayConfig{})
	fmt.Println(err != nil)
	// true
}
