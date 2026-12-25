package bucket

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"s3/internal/database"
	"s3/internal/filesystem"
	"strconv"
	"strings"
	"testing"
)

// Storage is created once per process, so all tests here share one directory.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "jasper-test")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := filesystem.New(dir); err != nil {
		log.Fatal(err)
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type stubDB struct{ database.Service }

func (stubDB) GetMultipartUpload(context.Context, string) (*database.MultipartUpload, error) {
	return &database.MultipartUpload{BucketName: "bkt", ObjectKey: "k", UserID: 1}, nil
}

// The 5 GiB limit applies to the decoded object, not to the aws-chunked framing around it.
func TestChunkedUploadLimit(t *testing.T) {
	const limit = 5 << 30
	h := &Handler{db: stubDB{}}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "UploadPart": h.uploadPartHandler}
	cases := []struct {
		decoded int64
		want    string
	}{
		{limit, "IncompleteBody"}, // size accepted, then the short test body fails
		{limit + 1, "EntityTooLarge"},
	}

	for name, handler := range handlers {
		for _, c := range cases {
			r := httptest.NewRequest(http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", strings.NewReader("0\r\n\r\n"))
			r.SetPathValue("key", "k")
			r.ContentLength = limit + 500_000
			r.Header.Set("X-Amz-Content-Sha256", "STREAMING-UNSIGNED-PAYLOAD-TRAILER")
			r.Header.Set("X-Amz-Decoded-Content-Length", strconv.FormatInt(c.decoded, 10))
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

			w := httptest.NewRecorder()
			handler(w, r.WithContext(ctx))
			if !strings.Contains(w.Body.String(), "<Code>"+c.want+"</Code>") {
				t.Errorf("%s, decoded %d: want %s, got %d %s", name, c.decoded, c.want, w.Code, w.Body)
			}
		}
	}
}
