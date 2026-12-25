package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"s3/internal/database"
	"strings"
	"testing"
)

// The response-* options used to be ignored, so a signed link couldn't give the download a file name.
func TestResponseHeaders(t *testing.T) {
	cases := []struct {
		option, header, value string
	}{
		{"response-cache-control", "Cache-Control", "max-age=60"},
		{"response-content-disposition", "Content-Disposition", `attachment; filename="invoice 1.pdf"`},
		{"response-content-encoding", "Content-Encoding", "gzip"},
		{"response-content-language", "Content-Language", "de"},
		{"response-content-type", "Content-Type", "application/pdf"},
		{"response-expires", "Expires", "Thu, 01 Jan 2027 00:00:00 GMT"},
	}

	h := &Handler{db: publicReadDB{}}
	for _, c := range cases {
		// Others must not be able to change how a public file is shown
		for auth, want := range map[string]int{"owner": http.StatusOK, "other": http.StatusBadRequest, "": http.StatusBadRequest} {
			r := httptest.NewRequest(http.MethodHead, "/bkt/public?"+c.option+"="+url.QueryEscape(c.value), nil)
			r.SetPathValue("bucket", "bkt")
			r.SetPathValue("key", "public")
			if auth != "" {
				r.Header.Set("Authorization", auth)
			}

			w := httptest.NewRecorder()
			h.getRouter(w, r)
			if w.Code != want {
				t.Errorf("auth %q, %s: want %d, got %d", auth, c.option, want, w.Code)
			}
			if got := w.Header().Get(c.header); (got == c.value) != (want == http.StatusOK) {
				t.Errorf("auth %q, %s: want %d, got %s: %q", auth, c.option, want, c.header, got)
			}
		}
	}
}

// An error is plain text, so a client that is told "gzip" can't read it.
func TestErrorIsNotCompressed(t *testing.T) {
	h := &Handler{db: downloadDB{}}
	r := httptest.NewRequest(http.MethodGet, "/bkt/k?response-content-encoding=gzip", nil)
	r.SetPathValue("key", "k")
	r.Header.Set("Range", "bytes=99-")
	ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1})
	ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{PermissionLevel: "read_write"})

	w := httptest.NewRecorder()
	h.getObjectHandler(w, r.WithContext(ctx))
	if w.Code != http.StatusRequestedRangeNotSatisfiable || !strings.Contains(w.Body.String(), "<Code>InvalidRange</Code>") {
		t.Fatalf("want 416 InvalidRange, got %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("want no Content-Encoding, got %q", got)
	}
}
