package main

import (
	"fmt"
	"github.com/goforj/web/middleware"
)

func main() {
	extractors, err := middleware.CreateExtractors("header:X-API-Key,query:token")
	fmt.Println(err == nil, len(extractors))
	// true 2
}
