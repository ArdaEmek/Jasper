package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"s3/internal/filesystem"
	"testing"
	"time"
)

// The database also saves the part of the second, but Last-Modified can't show it
var downloadCreatedAt = time.Date(2026, 1, 2, 3, 4, 5, 600_000_000, time.UTC)

// downloadDB has one public object with the ETag "new" and the content "hello".
type downloadDB struct{ stubDB }

func (downloadDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return &database.Object{ObjectId: "download", ETag: "new", SizeBytes: 5, IsPublic: true, CreatedAt: downloadCreatedAt}, nil
}

func (downloadDB) GetObjectSegments(context.Context, string) ([]database.ObjectSegment, error) {
	return []database.ObjectSegment{{FileID: "download", Size: 5}}, nil
}

type writeDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *writeDeadlineRecorder) SetWriteDeadline(t time.Time) error {
	w.deadline = t
	return nil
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

		w := &writeDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
		h.getObjectHandler(w, r.WithContext(context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1})))
		// error answers have an XML body, so only the status is compared for them
		if w.Code != c.status || (c.status < 400 && w.Body.String() != c.body) {
			t.Errorf("%s, %s: %s: want %d %q, got %d %q", c.method, c.header, c.value, c.status, c.body, w.Code, w.Body)
		}
		if c.status >= 400 && w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s, %s: %s: the error must not be cacheable", c.method, c.header, c.value)
		}
		// Without a deadline, a client that stops reading holds the connection forever
		if c.body != "" && w.deadline.IsZero() {
			t.Errorf("%s, %s: %s: want a write deadline", c.method, c.header, c.value)
		}
	}
}

// If-Modified-Since used to be ignored, so the client downloaded an unchanged file again.
func TestIfModifiedSince(t *testing.T) {
	lastModified := downloadCreatedAt.Format(http.TimeFormat)
	secondBefore := downloadCreatedAt.Add(-time.Second).Format(http.TimeFormat)
	cases := []struct {
		since, ifNoneMatch string
		want               int
	}{
		{lastModified, "", http.StatusNotModified},
		{downloadCreatedAt.Add(time.Hour).Format(http.TimeFormat), "", http.StatusNotModified},
		{secondBefore, "", http.StatusOK},
		{"yesterday", "", http.StatusOK},
		// The ETag is more exact, so the date doesn't count
		{lastModified, `"old"`, http.StatusOK},
		{secondBefore, `"new"`, http.StatusNotModified},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodHead, "/bkt/k", nil)
		r.SetPathValue("key", "k")
		r.Header.Set("If-Modified-Since", c.since)
		if c.ifNoneMatch != "" {
			r.Header.Set("If-None-Match", c.ifNoneMatch)
		}

		w := httptest.NewRecorder()
		(&Handler{db: downloadDB{}}).getObjectHandler(w, r.WithContext(context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1})))
		if w.Code != c.want {
			t.Errorf("since %q, If-None-Match %q: want %d, got %d", c.since, c.ifNoneMatch, c.want, w.Code)
		}
	}
}

// If-Unmodified-Since used to be ignored, so a client could mix pieces of the old and the new file.
func TestIfUnmodifiedSince(t *testing.T) {
	lastModified := downloadCreatedAt.Format(http.TimeFormat)
	secondBefore := downloadCreatedAt.Add(-time.Second).Format(http.TimeFormat)
	cases := []struct {
		since, ifMatch string
		want           int
	}{
		{lastModified, "", http.StatusOK},
		{downloadCreatedAt.Add(time.Hour).Format(http.TimeFormat), "", http.StatusOK},
		{secondBefore, "", http.StatusPreconditionFailed},
		{"yesterday", "", http.StatusOK},
		// The ETag is more exact, so the date doesn't count
		{secondBefore, `"new"`, http.StatusOK},
		{lastModified, `"old"`, http.StatusPreconditionFailed},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodHead, "/bkt/k", nil)
		r.SetPathValue("key", "k")
		r.Header.Set("If-Unmodified-Since", c.since)
		if c.ifMatch != "" {
			r.Header.Set("If-Match", c.ifMatch)
		}

		w := httptest.NewRecorder()
		(&Handler{db: downloadDB{}}).getObjectHandler(w, r.WithContext(context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1})))
		if w.Code != c.want {
			t.Errorf("since %q, If-Match %q: want %d, got %d", c.since, c.ifMatch, c.want, w.Code)
		}
	}
}
