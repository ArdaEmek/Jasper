package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type emptyBucketDB struct{ publicReadDB }

func (emptyBucketDB) IsBucketEmpty(context.Context, int, string) (bool, error) { return true, nil }

func (emptyBucketDB) DeleteBucket(context.Context, string, int, string) error { return nil }

// A 200 here used to look like an error to the MinIO client, which only accepts 204.
func TestDeleteBucketStatus(t *testing.T) {
	r := httptest.NewRequest(http.MethodDelete, "/bkt", nil)
	r.SetPathValue("bucket", "bkt")
	r.Header.Set("Authorization", "owner")

	w := httptest.NewRecorder()
	(&Handler{db: emptyBucketDB{}}).deleteRouter(w, r)
	if location := w.Header().Get("Location"); w.Code != http.StatusNoContent || location != "" {
		t.Errorf("want 204 without Location, got %d %q", w.Code, location)
	}
}
