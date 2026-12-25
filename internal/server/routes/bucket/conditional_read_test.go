package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"s3/internal/filesystem"
	"testing"
)

// downloadDB has one public object with the ETag "new" and the content "hello".
type downloadDB struct{ stubDB }

func (downloadDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return &database.Object{ObjectId: "download", ETag: "new", SizeBytes: 5, IsPublic: true}, nil
}

func (downloadDB) GetObjectSegments(context.Context, string) ([]database.ObjectSegment, error) {
	return []database.ObjectSegment{{FileID: "download", Size: 5}}, nil
}

func TestConditionalReads(t *testing.T) {
	fw, err := filesystem.GetInstance().WriteFile("download")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		method, header, value string
		status                int
		body                  string
	}{
		{http.MethodGet, "X-Unrelated", "x", http.StatusPartialContent, "he"},
		{http.MethodGet, "If-Match", `"new"`, http.StatusPartialContent, "he"},
		{http.MethodGet, "If-Match", "*", http.StatusPartialContent, "he"},
		{http.MethodGet, "If-Match", `"old"`, http.StatusPreconditionFailed, ""},
		{http.MethodGet, "If-None-Match", `"old"`, http.StatusPartialContent, "he"},
		{http.MethodGet, "If-None-Match", `"old", W/"new"`, http.StatusNotModified, ""},
		{http.MethodGet, "If-Range", `"new"`, http.StatusPartialContent, "he"},
		{http.MethodGet, "If-Range", `"old"`, http.StatusOK, "hello"},
		{http.MethodGet, "Range", "bytes=99-", http.StatusRequestedRangeNotSatisfiable, ""},
		{http.MethodHead, "X-Unrelated", "x", http.StatusOK, ""},
		{http.MethodHead, "If-Match", `"old"`, http.StatusPreconditionFailed, ""},
		{http.MethodHead, "If-None-Match", `"new"`, http.StatusNotModified, ""},
	}

	h := &Handler{db: downloadDB{}}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, "/bkt/k", nil)
		r.SetPathValue("key", "k")
		r.Header.Set("Range", "bytes=0-1")
		r.Header.Set(c.header, c.value)

		w := httptest.NewRecorder()
		h.getObjectHandler(w, r.WithContext(context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1})))
		// error answers have an XML body, so only the status is compared for them
		if w.Code != c.status || (c.status < 400 && w.Body.String() != c.body) {
			t.Errorf("%s, %s: %s: want %d %q, got %d %q", c.method, c.header, c.value, c.status, c.body, w.Code, w.Body)
		}
		if c.status >= 400 && w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s, %s: %s: the error must not be cacheable", c.method, c.header, c.value)
		}
	}
}
