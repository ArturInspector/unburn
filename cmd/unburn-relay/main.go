package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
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

	dataPath := os.Getenv("UNBURN_MARKET_DATA")
	if dataPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dataPath = filepath.Join(home, ".unburn", "market.json")
		}
	}

	srv := relay.NewServerWithDataPath(dataPath)
	fmt.Printf("unburn-market listening on %s (http://127.0.0.1%s | ws://.../ws | /api/markets)\n", addr, addr)

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(httpSrv.ListenAndServe())
}
