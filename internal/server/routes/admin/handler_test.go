package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithAuth(t *testing.T) {
	oldKey := adminEndpointKey
	adminEndpointKey = "right-key"
	t.Cleanup(func() { adminEndpointKey = oldKey })

	cases := []struct {
		token string
		want  int
	}{
		{"right-key", http.StatusOK},
		{"wrong-key", http.StatusUnauthorized},
		{"right-ke", http.StatusUnauthorized},
		{"right-key2", http.StatusUnauthorized},
		{"", http.StatusUnauthorized},
	}

	handler := (&Handler{}).withAuth(func(http.ResponseWriter, *http.Request) {})
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/admin/user", nil)
		r.Header.Set("Authorization", c.token)

		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != c.want {
			t.Errorf("%q: want %d, got %d", c.token, c.want, w.Code)
		}
	}
}

// If admin is off, its pages must not exist, not even with the right key.
func TestAdminOff(t *testing.T) {
	oldEnabled := adminEndpointEnabled
	t.Cleanup(func() { adminEndpointEnabled = oldEnabled })

	for _, enabled := range []string{"true", "false", ""} {
		adminEndpointEnabled = enabled
		mux := http.NewServeMux()
		(&Handler{}).RegisterEndpoints(mux)
		for _, c := range []struct{ method, path string }{
			{http.MethodGet, "/admin/user"},
			{http.MethodPost, "/admin/user"},
			{http.MethodGet, "/admin/apikey"},
			{http.MethodPost, "/admin/apikey"},
		} {
			_, pattern := mux.Handler(httptest.NewRequest(c.method, c.path, nil))
			if exists := pattern != ""; exists != (enabled == "true") {
				t.Errorf("enabled %q, %s %s: want %t, got %t", enabled, c.method, c.path, enabled == "true", exists)
			}
		}
	}
}
