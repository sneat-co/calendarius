package api4calendarius

import (
	"net/http"
	"testing"
)

func TestRegisterHttpRoutes(t *testing.T) {
	routes := make(map[string]http.HandlerFunc)
	RegisterHttpRoutes(func(method, path string, handler http.HandlerFunc) {
		routes[method+" "+path] = handler
	})
	if len(routes) != 30 {
		t.Fatalf("expected 30 routes, got %d", len(routes))
	}
}
