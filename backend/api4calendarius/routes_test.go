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
	if len(routes) != 26 {
		t.Fatalf("expected 26 routes, got %d", len(routes))
	}
}
