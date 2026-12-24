package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.deadline = t
	return nil
}

// Without a read deadline, a client that never sends its body holds the connection forever.
func TestBodyReadDeadline(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := (&Server{}).corsMiddleware(next)

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodOptions} {
		for _, body := range []string{"", "x"} {
			w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			h.ServeHTTP(w, httptest.NewRequest(method, "/bkt/k", strings.NewReader(body)))
			if got, want := !w.deadline.IsZero(), body != ""; got != want {
				t.Errorf("%s with body %q: want deadline %v, got %v", method, body, want, got)
			}
		}
	}
}

// Browsers used to block every metadata header except X-Amz-Meta-Unique-Id.
func TestCORSHeaders(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := (&Server{}).corsMiddleware(next)
	cases := []struct{ method, header, want string }{
		{http.MethodOptions, "Access-Control-Allow-Headers", "*, Authorization"}, // * doesn't include Authorization
		{http.MethodGet, "Access-Control-Expose-Headers", "*"},
	}

	for _, c := range cases {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, "/bkt/k", nil))
		if got := w.Header().Get(c.header); got != c.want {
			t.Errorf("%s %s: want %q, got %q", c.method, c.header, c.want, got)
		}
	}
}
