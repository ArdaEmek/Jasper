package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strconv"
	"strings"
	"testing"
	"time"
)

// listFieldsDB has one uploaded part and one object.
type listFieldsDB struct{ stubDB }

var listedAt = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func (listFieldsDB) ListMultipartUploadParts(context.Context, string, int, int) ([]database.MultipartUploadPart, error) {
	return []database.MultipartUploadPart{{PartNumber: 1, ETag: "etag", Size: 5, FileID: "file", CreatedAt: listedAt}}, nil
}

func (listFieldsDB) ListObjectsV2(context.Context, int, string, string, string, string, int) (*database.ListObjectsV2Result, error) {
	return &database.ListObjectsV2Result{Objects: []database.Object{{ObjectKey: "k", CreatedAt: listedAt}}}, nil
}

// Parts used to have CreatedAt and FileID instead of LastModified, and Owner was only a number.
func TestListFields(t *testing.T) {
	h := &Handler{db: listFieldsDB{}}
	cases := []struct {
		handler       http.HandlerFunc
		query         string
		want, notWant string
	}{
		{h.listPartsHandler, "uploadId=u", "<Size>5</Size><LastModified>2026-12-25T10:00:00Z</LastModified></Part>", "<FileID>"},
		{h.listObjectsHandler, "list-type=2&fetch-owner=true", "<Owner><ID>1</ID><DisplayName>user</DisplayName></Owner>", ""},
		{h.listObjectsHandler, "list-type=2", "<Key>k</Key>", "<Owner>"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/bkt/k?"+c.query, nil)
		r.SetPathValue("key", "k")
		ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1, Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1, Name: "user"})

		w := httptest.NewRecorder()
		c.handler(w, r.WithContext(ctx))
		got := w.Body.String()
		if !strings.Contains(got, c.want) || (c.notWant != "" && strings.Contains(got, c.notWant)) {
			t.Errorf("%s: want %s without %q, got %s", c.query, c.want, c.notWant, got)
		}
	}
}

// accessDB has 4 parts and always returns all of them.
func TestListPartsPages(t *testing.T) {
	cases := []struct{ maxParts, want string }{
		{"2", "<NextPartNumberMarker>2</NextPartNumberMarker><MaxParts>2</MaxParts><IsTruncated>true</IsTruncated>"},
		{"4", "<NextPartNumberMarker>0</NextPartNumberMarker><MaxParts>4</MaxParts><IsTruncated>false</IsTruncated>"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/mine/k?uploadId=right&max-parts="+c.maxParts, nil)
		r.Header.Set("Authorization", "x")

		w := httptest.NewRecorder()
		(&Handler{db: &accessDB{}}).ServeHTTP(w, r)
		parts := strconv.Itoa(strings.Count(w.Body.String(), "<Part>"))
		if parts != c.maxParts || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("max-parts %s: want %s, got %s", c.maxParts, c.want, w.Body)
		}
	}
}
