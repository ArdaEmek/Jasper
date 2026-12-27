package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// A wrong CRC32C, SHA-1 or SHA-256 used to be ignored, so a damaged file was saved.
func TestUploadChecksums(t *testing.T) {
	h := &Handler{db: stubDB{}}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "UploadPart": h.uploadPartHandler}
	cases := []struct{ name, checksum string }{ // Checksums of 123456789
		{"Content-MD5", "JfnnlDI7RTiF9RgfG2JNCw=="},
		{"x-amz-checksum-crc32", "y/Q5Jg=="},
		{"x-amz-checksum-crc32c", "4waSgw=="},
		{"x-amz-checksum-crc64nvme", "rosUhgp5mIg="},
		{"x-amz-checksum-sha1", "98O8HYCOBHMq32eZZczDTKeuNEE="},
		{"x-amz-checksum-sha256", "FeKw08M4keuw8e9gnsQZQgwg4yDOlMZfvIwzEkSOsiU="},
	}

	upload := func(handler http.HandlerFunc, sentAs, name, checksum string) *httptest.ResponseRecorder {
		body := "123456789"
		if sentAs == "trailer" {
			body = "9\r\n123456789\r\n0\r\n" + name + ":" + checksum + "\r\n\r\n"
		}

		r := httptest.NewRequest(http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", strings.NewReader(body))
		r.SetPathValue("key", "k")
		switch sentAs {
		case "header":
			r.Header.Set(name, checksum)
		case "query":
			r.URL.RawQuery += "&" + name + "=" + url.QueryEscape(checksum)
		case "trailer":
			r.Header.Set("X-Amz-Trailer", name)
			r.Header.Set("X-Amz-Content-Sha256", "STREAMING-UNSIGNED-PAYLOAD-TRAILER")
			r.Header.Set("X-Amz-Decoded-Content-Length", "9")
		}
		ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		return w
	}

	for handlerName, handler := range handlers {
		for _, c := range cases {
			for _, sentAs := range []string{"header", "query", "trailer"} {
				if c.name == "Content-MD5" && sentAs != "header" {
					continue // S3 only knows it as a header
				}

				if w := upload(handler, sentAs, c.name, c.checksum); w.Code != http.StatusOK {
					t.Errorf("%s, right %s as %s: want 200, got %d %s", handlerName, c.name, sentAs, w.Code, w.Body)
				}

				w := upload(handler, sentAs, c.name, "AAAA"+c.checksum[4:])
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>BadDigest</Code>") {
					t.Errorf("%s, wrong %s as %s: want 400 BadDigest, got %d %s", handlerName, c.name, sentAs, w.Code, w.Body)
				}
			}
		}

		w := upload(handler, "header", "Content-MD5", "not an MD5")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>InvalidDigest</Code>") {
			t.Errorf("%s, broken Content-MD5: want 400 InvalidDigest, got %d %s", handlerName, w.Code, w.Body)
		}
	}
}
