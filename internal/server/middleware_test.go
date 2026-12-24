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
