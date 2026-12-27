package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// takenDB already has the buckets "mine" and "theirs", and one with an old name that is no longer allowed.
type takenDB struct{ routeDB }

func (db *takenDB) GetBucketByName(_ context.Context, name string) (*database.Bucket, error) {
	owner := map[string]int{"mine": 1, "Old Name": 1, "theirs": 2}[name]
	if owner == 0 {
		return nil, nil
	}
	return &database.Bucket{Id: 1, Name: name, OwnerId: owner}, nil
}

func (db *takenDB) CreateBucket(ctx context.Context, name string, _ int, _ string) (*database.Bucket, error) {
	if existing, _ := db.GetBucketByName(ctx, name); existing != nil {
		return nil, database.ErrBucketExists
	}
	return &database.Bucket{Name: name}, nil
}

// A name that was taken between the check and the insert used to answer 500.
func TestBucketNames(t *testing.T) {
	cases := []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodPut, "/new", http.StatusOK, ""},
		{http.MethodPut, "/mine", http.StatusConflict, "BucketAlreadyOwnedByYou"},
		{http.MethodPut, "/theirs", http.StatusConflict, "BucketAlreadyExists"},
		{http.MethodPut, "/admin", http.StatusBadRequest, "InvalidBucketName"},
		{http.MethodPut, "/Old%20Name", http.StatusBadRequest, "InvalidBucketName"},

		// The rules are only for new buckets, or the files in older ones would be lost
		{http.MethodGet, "/Old%20Name", http.StatusOK, ""},
		{http.MethodDelete, "/Old%20Name", http.StatusNoContent, ""},
		{http.MethodGet, "/ab", http.StatusNotFound, "NoSuchBucket"},
		{http.MethodGet, "/ab/k", http.StatusNotFound, "NoSuchBucket"},
		{http.MethodDelete, "/ab", http.StatusNotFound, "NoSuchBucket"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(c.method, "http://localhost"+c.path, nil)
		r.Header.Set("Authorization", "x")

		w := httptest.NewRecorder()
		(&Handler{db: &takenDB{}}).ServeHTTP(w, r)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.code) {
			t.Errorf("%s %s: want %d %q, got %d %s", c.method, c.path, c.status, c.code, w.Code, w.Body)
		}
	}
}

// An SDK that puts the bucket in the host name got a 200 for its upload, but the file was thrown away.
func TestCreateBucketBody(t *testing.T) {
	cases := []struct {
		body   string
		status int
		want   string
	}{
		{"", http.StatusOK, "create bucket photo.jpg"},
		{`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>eu-west-1</LocationConstraint></CreateBucketConfiguration>`, http.StatusOK, "create bucket photo.jpg"},
		{"content of a photo", http.StatusBadRequest, ""},
		{"<html></html>", http.StatusBadRequest, ""},
	}

	for _, c := range cases {
		db := &routeDB{}
		r := httptest.NewRequest(http.MethodPut, "http://my-bucket.localhost/photo.jpg", strings.NewReader(c.body))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

		w := httptest.NewRecorder()
		(&Handler{db: db}).ServeHTTP(w, r)
		if w.Code != c.status || db.action != c.want {
			t.Errorf("body %q: want %d %q, got %d %q", c.body, c.status, c.want, w.Code, db.action)
		}
	}
}
