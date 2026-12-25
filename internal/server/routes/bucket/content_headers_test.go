package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// contentHeadersDB keeps the last upload and object in memory.
type contentHeadersDB struct {
	conditionDB
	upload database.MultipartUpload
	object database.Object
}

func (db *contentHeadersDB) CreateMultipartUpload(_ context.Context, uploadID, bucketName, objectKey string, userID int, _, _, _, contentEncoding, cacheControl string, _ map[string]string, _ bool) error {
	db.upload = database.MultipartUpload{UploadID: uploadID, BucketName: bucketName, ObjectKey: objectKey, UserID: userID,
		ContentEncoding: contentEncoding, CacheControl: cacheControl}
	return nil
}

func (db *contentHeadersDB) GetMultipartUpload(context.Context, string) (*database.MultipartUpload, error) {
	return &db.upload, nil
}

func (db *contentHeadersDB) CompleteMultipartUpload(_ context.Context, _ string, _ map[int]string, o database.Object, _ []database.ObjectSegment, _ *database.WriteCondition) ([]string, []string, error) {
	db.object = o
	return nil, nil, nil
}

func (db *contentHeadersDB) ReplaceObject(_ context.Context, o database.Object, _ []database.ObjectSegment, _ *database.WriteCondition) ([]string, error) {
	db.object = o
	return nil, nil
}

func (db *contentHeadersDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return &db.object, nil
}

// Content-Encoding and Cache-Control used to be dropped, so browsers showed compressed files as garbage.
func TestContentHeaders(t *testing.T) {
	db := &contentHeadersDB{}
	h := &Handler{db: db}
	send := func(handler http.HandlerFunc, method, target, body, encoding, cache string) http.Header {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.SetPathValue("key", "k")
		if encoding != "" {
			r.Header.Set("Content-Encoding", encoding)
		}
		if cache != "" {
			r.Header.Set("Cache-Control", cache)
		}
		ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1})
		ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{UserId: 1, PermissionLevel: "read_write"})

		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: want 200, got %d %s", method, target, w.Code, w.Body)
		}
		return w.Header()
	}

	uploads := map[string]func(encoding, cache string){
		"PutObject": func(encoding, cache string) {
			send(h.putObjectHandler, http.MethodPut, "/bkt/k", "a", encoding, cache)
		},
		"multipart": func(encoding, cache string) {
			send(h.createMultipartUploadHandler, http.MethodPost, "/bkt/k?uploads", "", encoding, cache)
			send(h.completeMultipartUploadHandler, http.MethodPost, "/bkt/k?uploadId=u", "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"+
				partETag+"</ETag></Part></CompleteMultipartUpload>", "", "")
		},
	}
	cases := []struct {
		encoding, cache         string
		wantEncoding, wantCache string
	}{
		{"", "", "", "private, no-store"},
		{"gzip", "max-age=60", "gzip", "max-age=60"},
		{"aws-chunked", "", "", "private, no-store"}, // Only describes the upload, not the file
		{"aws-chunked,gzip", "", "gzip", "private, no-store"},
		{"gzip, br, aws-chunked", "", "gzip,br", "private, no-store"},
	}
	for name, upload := range uploads {
		for _, c := range cases {
			upload(c.encoding, c.cache)

			got := send(h.getObjectHandler, http.MethodHead, "/bkt/k", "", "", "")
			if got.Get("Content-Encoding") != c.wantEncoding || got.Get("Cache-Control") != c.wantCache {
				t.Errorf("%s, encoding %q, cache %q: want %q and %q, got %q and %q", name, c.encoding, c.cache,
					c.wantEncoding, c.wantCache, got.Get("Content-Encoding"), got.Get("Cache-Control"))
			}
		}
	}

	db.object.CacheControl = "max-age=60"
	if got := send(h.getObjectHandler, http.MethodHead, "/bkt/k?response-cache-control=no-cache", "", "", "").Get("Cache-Control"); got != "no-cache" {
		t.Errorf("want the value from the link, got %q", got)
	}
}
