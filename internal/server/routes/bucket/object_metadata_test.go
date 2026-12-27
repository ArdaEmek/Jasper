package bucket

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// metadataDB keeps the metadata and visibility of the last upload.
type metadataDB struct {
	stubDB
	metadata map[string]string
	isPublic bool
}

func (db *metadataDB) CreateMultipartUpload(_ context.Context, _, _, _ string, _ int, _, _, _, _, _ string, metadata map[string]string, isPublic bool) error {
	db.metadata, db.isPublic = metadata, isPublic
	return nil
}

func (db *metadataDB) ReplaceObject(_ context.Context, o database.Object, _ []database.ObjectSegment, _ *database.WriteCondition) ([]string, error) {
	db.metadata, db.isPublic = o.CustomMetadata, o.IsPublic
	return nil, nil
}

func TestMetadataAndACL(t *testing.T) {
	db := &metadataDB{}
	h := &Handler{db: db}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "CreateMultipartUpload": h.createMultipartUploadHandler}
	cases := []struct {
		query, header, value string
		want                 string // Error code, empty if accepted
		metadata             map[string]string
		isPublic             bool
	}{
		{"", "X-Amz-Acl", "", "", nil, false},
		{"", "X-Amz-Acl", "private", "", nil, false},
		{"", "X-Amz-Acl", "public-read", "", nil, true},
		{"x-amz-acl=public-read", "X-Amz-Acl", "", "", nil, true},
		{"x-amz-acl=public-read", "X-Amz-Acl", "private", "", nil, false},
		{"", "X-Amz-Acl", "bucket-owner-read", "", nil, false},
		{"", "X-Amz-Acl", "bucket-owner-full-control", "", nil, false}, // Used to be refused, but some AWS scripts always send it
		{"", "X-Amz-Acl", "public-read-write", "NotImplemented", nil, false},
		{"", "X-Amz-Meta-Color", "Red", "", map[string]string{"color": "Red"}, false},
		{"", "X-Amz-Meta-A", strings.Repeat("a", 2047), "", map[string]string{"a": strings.Repeat("a", 2047)}, false},
		{"", "X-Amz-Meta-A", strings.Repeat("a", 2048), "MetadataTooLarge", nil, false},
		// The JavaScript SDK puts the metadata in the link, it used to be lost. A header wins over the link.
		{"x-amz-meta-color=Red", "X-Amz-Acl", "", "", map[string]string{"color": "Red"}, false},
		{"x-amz-meta-color=Red", "X-Amz-Meta-Color", "Blue", "", map[string]string{"color": "Blue"}, false},
		{"x-amz-meta-a=" + strings.Repeat("a", 2048), "X-Amz-Acl", "", "MetadataTooLarge", nil, false},
	}

	for name, handler := range handlers {
		for _, c := range cases {
			r := httptest.NewRequest(http.MethodPut, "/bkt/k?"+c.query, strings.NewReader("a"))
			r.SetPathValue("key", "k")
			r.Header.Set(c.header, c.value)
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{UserId: 1})

			db.metadata, db.isPublic = nil, false
			w := httptest.NewRecorder()
			handler(w, r.WithContext(ctx))

			if c.want != "" {
				if !strings.Contains(w.Body.String(), "<Code>"+c.want+"</Code>") || db.metadata != nil {
					t.Errorf("%s, %s %s: %.20s: want %s, got %d %s", name, c.query, c.header, c.value, c.want, w.Code, w.Body)
				}
				continue
			}

			if w.Code != http.StatusOK || !maps.Equal(db.metadata, c.metadata) || db.isPublic != c.isPublic {
				t.Errorf("%s, %s %s: %.20s: want 200 %v, public %v, got %d %v, public %v", name, c.query, c.header, c.value,
					c.metadata, c.isPublic, w.Code, db.metadata, db.isPublic)
			}
		}
	}
}
