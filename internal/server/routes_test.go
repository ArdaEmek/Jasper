package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Every request used to go through http.ServeMux, which answers 307 for "//".
func TestRoutesDontRedirect(t *testing.T) {
	w := httptest.NewRecorder()
	// An upload without a login is refused before the database is needed
	(&Server{}).RegisterRoutes().ServeHTTP(w, httptest.NewRequest(http.MethodPut, "http://localhost/bkt/photos//cat.jpg", nil))
	if w.Code != http.StatusForbidden {
		t.Errorf("want %d, got %d", http.StatusForbidden, w.Code)
	}
}
