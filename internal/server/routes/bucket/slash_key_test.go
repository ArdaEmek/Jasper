package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// routeDB accepts every signature and remembers what the request did.
type routeDB struct {
	stubDB
	action string
}

func (db *routeDB) ValidateHeaderAuth(context.Context, *http.Request) (*database.User, *database.ApiKey, *database.AuthError) {
	return &database.User{Id: 1}, &database.ApiKey{UserId: 1, PermissionLevel: "read_write"}, nil
}

func (db *routeDB) GetBucketByName(_ context.Context, name string) (*database.Bucket, error) {
	return &database.Bucket{Id: 1, Name: name, OwnerId: 1}, nil
}

func (db *routeDB) ListBucketsByOwnerId(context.Context, int) ([]database.Bucket, error) {
	db.action = "list buckets"
	return nil, nil
}

func (db *routeDB) CreateBucket(_ context.Context, name string, _ int, _ string) (*database.Bucket, error) {
	db.action = "create bucket " + name
	return &database.Bucket{Name: name}, nil
}

func (db *routeDB) IsBucketEmpty(context.Context, int, string) (bool, error) {
	return true, nil
}

func (db *routeDB) DeleteBucket(_ context.Context, name string, _ int, _ string) error {
	db.action = "delete bucket " + name
	return nil
}

func (db *routeDB) ListObjectsV2(context.Context, int, string, string, string, string, int) (*database.ListObjectsV2Result, error) {
	db.action = "list files"
	return &database.ListObjectsV2Result{}, nil
}

func (db *routeDB) GetObjectByKey(_ context.Context, _ int, key string) (*database.Object, error) {
	db.action = "read " + key
	return &database.Object{ObjectId: key, ObjectKey: key}, nil
}

func (db *routeDB) ReplaceObject(_ context.Context, o database.Object, _ []database.ObjectSegment, _ *database.WriteCondition) ([]string, error) {
	db.action = "save " + o.ObjectKey
	return nil, nil
}

func (db *routeDB) DeleteObject(_ context.Context, objectID string) ([]string, error) {
	db.action = "delete " + objectID
	return nil, nil
}

// Names with "//" or ".." used to get a redirect to another name, so these files couldn't be saved or read.
func TestSlashKeys(t *testing.T) {
	cases := []struct {
		method, path, want string
		status             int
	}{
		{http.MethodGet, "/", "list buckets", http.StatusOK},
		{http.MethodGet, "/bkt", "list files", http.StatusOK},
		{http.MethodGet, "/bkt/", "list files", http.StatusOK},
		// These used to list up to 1000 files and throw the list away
		{http.MethodHead, "/bkt", "", http.StatusOK},
		{http.MethodHead, "/bkt/", "", http.StatusOK},
		{http.MethodDelete, "/bkt", "delete bucket bkt", http.StatusNoContent},
		{http.MethodDelete, "/bkt/", "delete bucket bkt", http.StatusNoContent},

		{http.MethodHead, "/bkt/photos/cat.jpg", "read photos/cat.jpg", http.StatusOK},
		{http.MethodHead, "/bkt/photos//cat.jpg", "read photos//cat.jpg", http.StatusOK},
		{http.MethodHead, "/bkt/photos%2F%2Fa%20b.jpg", "read photos//a b.jpg", http.StatusOK},
		{http.MethodHead, "/bkt/a/../b", "read a/../b", http.StatusOK},
		{http.MethodHead, "/bkt/photos/", "read photos/", http.StatusOK},
		{http.MethodPut, "/bkt/photos//cat.jpg", "save photos//cat.jpg", http.StatusOK},
		{http.MethodDelete, "/bkt/photos//cat.jpg", "delete photos//cat.jpg", http.StatusNoContent},

		// "/" is a file name too, so this must never touch the bucket itself
		{http.MethodHead, "/bkt//", "read /", http.StatusOK},
		{http.MethodPut, "/bkt//", "save /", http.StatusOK},
		{http.MethodDelete, "/bkt//", "delete /", http.StatusNoContent},

		{http.MethodPatch, "/bkt/k", "", http.StatusMethodNotAllowed},
	}

	for _, c := range cases {
		db := &routeDB{}
		r := httptest.NewRequest(c.method, "http://localhost"+c.path, strings.NewReader(""))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

		w := httptest.NewRecorder()
		(&Handler{db: db}).ServeHTTP(w, r)
		if w.Code != c.status || db.action != c.want {
			t.Errorf("%s %s: want %d %q, got %d %q", c.method, c.path, c.status, c.want, w.Code, db.action)
		}
	}
}
