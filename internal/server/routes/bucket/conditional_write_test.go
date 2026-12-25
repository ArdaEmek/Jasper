package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

const partETag = "0cc175b9c0f1b6a831c399e269772661"

// conditionDB acts as if the key exists for If-None-Match and is missing for If-Match.
type conditionDB struct{ stubDB }

func conditionError(cond *database.WriteCondition) error {
	switch {
	case cond.IfNoneMatch == "*":
		return database.ErrPreconditionFailed
	case cond.IfMatch != "":
		return database.ErrNoSuchKey
	}
	return nil
}

func (conditionDB) ReplaceObject(_ context.Context, _ database.Object, _ []database.ObjectSegment, cond *database.WriteCondition) ([]string, error) {
	return nil, conditionError(cond)
}

func (conditionDB) CompleteMultipartUpload(_ context.Context, _ string, _ map[int]string, _ database.Object, _ []database.ObjectSegment, cond *database.WriteCondition) ([]string, []string, error) {
	return nil, nil, conditionError(cond)
}

func (conditionDB) ListMultipartUploadParts(context.Context, string, int, int) ([]database.MultipartUploadPart, error) {
	return []database.MultipartUploadPart{{PartNumber: 1, ETag: partETag, Size: 1, FileID: "part"}}, nil
}

func TestConditionalWriteHeaders(t *testing.T) {
	h := &Handler{db: conditionDB{}}
	handlers := []struct {
		name, body string
		handler    http.HandlerFunc
	}{
		{"PutObject", "a", h.putObjectHandler},
		{"CompleteMultipartUpload", "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + partETag +
			"</ETag></Part></CompleteMultipartUpload>", h.completeMultipartUploadHandler},
	}
	cases := []struct {
		header, value string
		status        int
		code          string
	}{
		{"If-None-Match", "*", http.StatusPreconditionFailed, "PreconditionFailed"},
		{"If-Match", `"etag"`, http.StatusNotFound, "NoSuchKey"},
		{"If-None-Match", `"etag"`, http.StatusNotImplemented, "NotImplemented"},
		{"X-Unrelated", "x", http.StatusOK, ""},
	}

	for _, target := range handlers {
		for _, c := range cases {
			r := httptest.NewRequest(http.MethodPut, "/bkt/k?uploadId=u", strings.NewReader(target.body))
			r.SetPathValue("key", "k")
			r.Header.Set(c.header, c.value)
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

			w := httptest.NewRecorder()
			target.handler(w, r.WithContext(ctx))
			if w.Code != c.status || (c.code != "" && !strings.Contains(w.Body.String(), "<Code>"+c.code+"</Code>")) {
				t.Errorf("%s, %s: %s: want %d %s, got %d %s", target.name, c.header, c.value, c.status, c.code, w.Code, w.Body)
			}
		}
	}
}
