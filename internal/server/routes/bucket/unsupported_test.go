package bucket

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Unsupported operations used to run as a plain PUT, DELETE or GET, and could destroy the object or bucket.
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
		// The JavaScript SDK puts the copy source in the link, this used to replace the object with an empty one.
		{http.MethodPut, "/bkt/k?x-amz-copy-source=%2Fbkt%2Fother", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?partNumber=1&uploadId=u&x-amz-copy-source=%2Fbkt%2Fother", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt?versioning", "", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt?policy", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?policy", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?uploads", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?versions", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt/k?attributes", "k", "", http.StatusNotImplemented},
		// Supported: gets past the guard, then fails auth because the request is unsigned.
		{http.MethodPut, "/bkt/k?x-amz-acl=public-read", "k", "", http.StatusForbidden},
		{http.MethodDelete, "/bkt/k", "k", "", http.StatusForbidden},
		{http.MethodGet, "/bkt?list-type=2", "", "", http.StatusForbidden},
		{http.MethodGet, "/bkt?location", "", "", http.StatusForbidden},
		{http.MethodGet, "/bkt/k?uploadId=u", "k", "", http.StatusForbidden},
	}

	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.url, nil)
		r.SetPathValue("bucket", "bkt")
		r.SetPathValue("key", c.key)
		if c.copySource != "" {
			r.Header.Set("X-Amz-Copy-Source", c.copySource)
		}

		w := httptest.NewRecorder()
		switch c.method {
		case http.MethodPut:
			h.putRouter(w, r)
		case http.MethodDelete:
			h.deleteRouter(w, r)
		default:
			h.getRouter(w, r)
		}
		if w.Code != c.want {
			t.Errorf("%s %s (copy %q): want %d, got %d", c.method, c.url, c.copySource, c.want, w.Code)
		}
	}
}

func TestGetBucketLocation(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/bkt?location", nil)
	r.SetPathValue("bucket", "bkt")
	r.Header.Set("Authorization", "owner")

	w := httptest.NewRecorder()
	(&Handler{db: publicReadDB{}}).getRouter(w, r)
	want := `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`
	if w.Code != http.StatusOK || !strings.HasSuffix(w.Body.String(), want) {
		t.Errorf("want 200 %s, got %d %s", want, w.Code, w.Body)
	}
}
