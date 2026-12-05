package main

import (
	"fmt"
	"github.com/goforj/web/middleware"
	"golang.org/x/time/rate"
	"time"
)

func main() {
	store := middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{Rate: rate.Every(time.Second)})
	allowed, _ := store.Allow("192.0.2.1")
	fmt.Println(allowed)
	// true
}
