package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"testing"
)

// publicReadDB has a bucket owned by user 1. The Authorization header is the name of the user.
type publicReadDB struct{ database.Service }

func (publicReadDB) ValidateHeaderAuth(_ context.Context, r *http.Request) (*database.User, *database.ApiKey, *database.AuthError) {
	id := 1
	if r.Header.Get("Authorization") == "other" {
		id = 2
	}
	return &database.User{Id: id}, &database.ApiKey{UserId: id, PermissionLevel: "read_write"}, nil
}

func (publicReadDB) GetBucketByName(context.Context, string) (*database.Bucket, error) {
	return &database.Bucket{Id: 1, OwnerId: 1}, nil
}

func (publicReadDB) GetObjectByKey(_ context.Context, _ int, key string) (*database.Object, error) {
	if key == "missing" {
		return nil, nil
	}
	return &database.Object{ObjectId: key, ETag: "etag", IsPublic: key == "public"}, nil
}

// A key of another user must give the same access as no key at all.
func TestPublicReads(t *testing.T) {
	cases := []struct {
		auth, key string
		want      int
	}{
		{"", "public", http.StatusOK},
		{"", "private", http.StatusForbidden},
		{"", "missing", http.StatusForbidden},
		{"other", "public", http.StatusOK},
		{"other", "private", http.StatusForbidden},
		{"other", "missing", http.StatusForbidden},
		{"owner", "public", http.StatusOK},
		{"owner", "private", http.StatusOK},
		{"owner", "missing", http.StatusNotFound},
	}

	h := &Handler{db: publicReadDB{}}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodHead, "/bkt/"+c.key, nil)
		r.SetPathValue("bucket", "bkt")
		r.SetPathValue("key", c.key)
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}

		w := httptest.NewRecorder()
		h.getRouter(w, r)
		if w.Code != c.want {
			t.Errorf("auth %q, %s file: want %d, got %d", c.auth, c.key, c.want, w.Code)
		}

		// An HTML file must not run scripts in the browser. Files read with a login, like signed links, had no protection.
		isProtected := w.Header().Get("Content-Security-Policy") == "sandbox" && w.Header().Get("X-Content-Type-Options") == "nosniff"
		if c.want == http.StatusOK && !isProtected {
			t.Errorf("auth %q, %s file: want the sandbox and nosniff headers, got %v", c.auth, c.key, w.Header())
		}
	}
}
