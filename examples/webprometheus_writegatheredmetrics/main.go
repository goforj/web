package main

import (
	"bytes"
	"fmt"
	"github.com/prometheus/client_golang/prometheus"
	"goforj.dev/web/webprometheus"
)

func main() {
	var buf bytes.Buffer
	err := webprometheus.WriteGatheredMetrics(&buf, prometheus.NewRegistry())
	fmt.Println(err == nil)
	// true
}
