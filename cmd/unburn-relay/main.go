package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/ArturInspector/unburn/internal/relay"
)

func main() {
	addr := os.Getenv("UNBURN_RELAY_ADDR")
	if addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = ":4243"
		}
	}

	srv := relay.NewServer()
	fmt.Printf("unburn-relay listening on %s (ws://.../ws | /api/orderbook)\n", addr)

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(httpSrv.ListenAndServe())
}
