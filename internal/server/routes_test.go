package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Every request used to go through http.ServeMux, which answers 307 for "//".
func TestRoutesDontRedirect(t *testing.T) {
	w := httptest.NewRecorder()
	// The bucket name is too short, so the answer comes before the database is needed
	(&Server{}).RegisterRoutes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost/ab/photos//cat.jpg", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("want %d, got %d", http.StatusBadRequest, w.Code)
	}
}
