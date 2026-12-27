package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

type objectInputDB struct{ signedBodyDB }

func (db *objectInputDB) CreateMultipartUpload(context.Context, string, string, string, int, string, string, string, string, string, map[string]string, bool) error {
	db.changed = true
	return nil
}

// PutObject used to notice a bad key or header only after the whole upload, and answered 500.
func TestObjectInput(t *testing.T) {
	db := &objectInputDB{}
	h := &Handler{db: db}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "CreateMultipartUpload": h.createMultipartUploadHandler}
	cases := []struct {
		name, key, header, value string
		want                     string // Error code, empty if accepted
	}{
		{"longest key", strings.Repeat("k", 1024), "", "", ""},
		{"key too long", strings.Repeat("k", 1025), "", "", "KeyTooLongError"},
		{"key too long in bytes", strings.Repeat("ü", 513), "", "", "KeyTooLongError"},
		{"key with broken UTF-8", "k\xff", "", "", "InvalidURI"},
		{"key with a zero byte", "k\x00", "", "", "InvalidURI"},
		{"longest type", "k", "Content-Type", strings.Repeat("t", 255), ""},
		{"type too long", "k", "Content-Type", strings.Repeat("t", 256), "MetadataTooLarge"},
		{"longest language", "k", "Content-Language", strings.Repeat("l", 50), ""},
		{"language too long", "k", "Content-Language", strings.Repeat("l", 51), "MetadataTooLarge"},
		{"headers too long together", "k", "Content-Disposition", strings.Repeat("d", 2048), "MetadataTooLarge"},
		{"cache rule too long", "k", "Cache-Control", strings.Repeat("c", 2048), "MetadataTooLarge"},
		{"type with broken UTF-8", "k", "Content-Type", "t\xff", "InvalidArgument"},
		{"language with broken UTF-8", "k", "Content-Language", "l\xff", "InvalidArgument"},
		{"file name with broken UTF-8", "k", "Content-Disposition", "d\xff", "InvalidArgument"},
		{"cache rule with broken UTF-8", "k", "Cache-Control", "c\xff", "InvalidArgument"},
		{"encoding with broken UTF-8", "k", "Content-Encoding", "e\xff", "InvalidArgument"},
		{"metadata with broken UTF-8", "k", "X-Amz-Meta-Name", "m\xff", "InvalidArgument"}, // Used to be saved with a wrong character
		{"metadata with UTF-8", "k", "X-Amz-Meta-Name", "café", ""},
		{"file name with an umlaut", "k", "Content-Disposition", `attachment; filename="ü.txt"`, ""},
	}

	for name, handler := range handlers {
		for _, c := range cases {
			body := strings.NewReader("a")
			r := httptest.NewRequest(http.MethodPut, "/bkt/k", body)
			r.SetPathValue("key", c.key)
			if c.header != "" {
				r.Header.Set(c.header, c.value)
			}
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{UserId: 1})

			db.changed = false
			w := httptest.NewRecorder()
			handler(w, r.WithContext(ctx))

			if c.want == "" {
				if w.Code != http.StatusOK || !db.changed {
					t.Errorf("%s, %s: want 200, got %d %s", name, c.name, w.Code, w.Body)
				}
				continue
			}

			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>"+c.want+"</Code>") {
				t.Errorf("%s, %s: want 400 %s, got %d %s", name, c.name, c.want, w.Code, w.Body)
			}
			if db.changed || body.Len() != 1 {
				t.Errorf("%s, %s: want nothing read or saved, got %d bytes left, saved: %v", name, c.name, body.Len(), db.changed)
			}
		}
	}
}
