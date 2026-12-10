package main

import (
	"fmt"
	"goforj.dev/web/middleware"
)

func main() {
	extractors, err := middleware.CreateExtractors("header:X-API-Key,query:token")
	fmt.Println(err == nil, len(extractors))
	// true 2
}
