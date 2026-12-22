package bucket

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Unsupported operations used to run as a plain PUT or DELETE and destroy the object or bucket.
func TestUnsupportedOperations(t *testing.T) {
	h := &Handler{}
	cases := []struct {
		method, url, key, copySource string
		want                         int
	}{
		{http.MethodPut, "/bkt/k?acl", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "/bkt/other", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", "k", "/bkt/other", http.StatusNotImplemented},
		{http.MethodPut, "/bkt?versioning", "", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt?policy", "", "", http.StatusNotImplemented},
		// Supported: gets past the guard, then fails auth because the request is unsigned.
		{http.MethodPut, "/bkt/k?x-amz-acl=public-read", "k", "", http.StatusForbidden},
		{http.MethodDelete, "/bkt/k", "k", "", http.StatusForbidden},
	}

	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.url, nil)
		r.SetPathValue("bucket", "bkt")
		r.SetPathValue("key", c.key)
		if c.copySource != "" {
			r.Header.Set("X-Amz-Copy-Source", c.copySource)
		}

		w := httptest.NewRecorder()
		if c.method == http.MethodPut {
			h.putRouter(w, r)
		} else {
			h.deleteRouter(w, r)
		}
		if w.Code != c.want {
			t.Errorf("%s %s (copy %q): want %d, got %d", c.method, c.url, c.copySource, c.want, w.Code)
		}
	}
}
