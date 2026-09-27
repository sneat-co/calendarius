// Command calendariusd is the calendarius backend service.
//
// This is a scaffold: it currently exposes only a health endpoint. The
// calendarius domain endpoints are served when the extension is registered by
// a host (see calendariusext.Extension()).
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sneat-co/calendarius/backend/internal/health"
)

var (
	listenAndServe = http.ListenAndServe
	logFatalf      = log.Fatalf
)

func main() {
	addr := os.Getenv("CALENDARIUS_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	mux := http.NewServeMux()
	mux.Handle("GET /health", health.Handler())

	log.Printf("calendariusd listening on %s", addr)
	if err := listenAndServe(addr, mux); err != nil {
		logFatalf("calendariusd failed: %v", err)
	}
}
