package main

import (
	"fmt"
	"github.com/prometheus/client_golang/prometheus"
	"goforj.dev/web/webprometheus"
)

func main() {
	metrics := webprometheus.MustNew(webprometheus.Config{Registerer: prometheus.NewRegistry(), Gatherer: prometheus.NewRegistry()})
	fmt.Println(metrics != nil)
	// true
}
