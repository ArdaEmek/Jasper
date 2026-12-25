package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

func (stubDB) ReplaceObject(context.Context, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, error) {
	return nil, nil
}

func (stubDB) SaveMultipartUploadPart(context.Context, string, int, string, int64, string) (*string, error) {
	return nil, nil
}

func TestUploadCRC64NVME(t *testing.T) {
	h := &Handler{db: stubDB{}}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "UploadPart": h.uploadPartHandler}
	cases := []struct {
		name, checksum string
		chunked        bool
		want           int
	}{
		{"trailer ok", "rosUhgp5mIg=", true, http.StatusOK},
		{"trailer wrong", "AAAAAAAAAAA=", true, http.StatusBadRequest},
		{"header ok", "rosUhgp5mIg=", false, http.StatusOK},
		{"header wrong", "AAAAAAAAAAA=", false, http.StatusBadRequest},
	}

	for name, handler := range handlers {
		for _, c := range cases {
			body := "123456789"
			if c.chunked {
				body = "9\r\n123456789\r\n0\r\nx-amz-checksum-crc64nvme:" + c.checksum + "\r\n\r\n"
			}
			r := httptest.NewRequest(http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", strings.NewReader(body))
			r.SetPathValue("key", "k")
			if c.chunked {
				r.Header.Set("X-Amz-Content-Sha256", "STREAMING-UNSIGNED-PAYLOAD-TRAILER")
				r.Header.Set("X-Amz-Decoded-Content-Length", "9")
			} else {
				r.Header.Set("X-Amz-Checksum-Crc64nvme", c.checksum)
			}
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

			w := httptest.NewRecorder()
			handler(w, r.WithContext(ctx))
			if w.Code != c.want || (c.want != http.StatusOK && !strings.Contains(w.Body.String(), "<Code>BadDigest</Code>")) {
				t.Errorf("%s, %s: want %d, got %d %s", name, c.name, c.want, w.Code, w.Body)
			}
		}
	}
}
