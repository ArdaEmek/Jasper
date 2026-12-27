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
