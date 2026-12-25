package bucket

import (
	"context"
	"crypto/md5"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"s3/internal/filesystem"
	"slices"
	"strings"
	"testing"
)

// multipartDB keeps the parts of one upload and the finished object in memory.
type multipartDB struct {
	stubDB
	parts  map[int]database.MultipartUploadPart
	object database.Object
	segs   []database.ObjectSegment
}

func (db *multipartDB) SaveMultipartUploadPart(_ context.Context, _ string, partNumber int, etag string, size int64, fileID string) (*string, error) {
	old, exists := db.parts[partNumber]
	db.parts[partNumber] = database.MultipartUploadPart{PartNumber: partNumber, ETag: etag, Size: size, FileID: fileID}
	if !exists {
		return nil, nil
	}
	return &old.FileID, nil
}

func (db *multipartDB) ListMultipartUploadParts(context.Context, string, int, int) ([]database.MultipartUploadPart, error) {
	return slices.Collect(maps.Values(db.parts)), nil
}

func (db *multipartDB) CompleteMultipartUpload(_ context.Context, _ string, _ map[int]string, o database.Object, segs []database.ObjectSegment, _ *database.WriteCondition) ([]string, []string, error) {
	db.object, db.segs = o, segs
	return nil, nil, nil
}

func (db *multipartDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return &db.object, nil
}

func (db *multipartDB) GetObjectSegments(context.Context, string) ([]database.ObjectSegment, error) {
	return db.segs, nil
}

// Uploads a big file in parts and downloads it again, with real files on disk.
func TestMultipartContent(t *testing.T) {
	db := &multipartDB{parts: map[int]database.MultipartUploadPart{}}
	h := &Handler{db: db}
	send := func(handler http.HandlerFunc, method, target, body, rangeHeader string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.SetPathValue("key", "k")
		r.Header.Set("Range", rangeHeader)
		ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1})
		ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{UserId: 1, PermissionLevel: "read_write"})

		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		if w.Code != status {
			t.Fatalf("%s %s, range %q: want %d, got %d", method, target, rangeHeader, status, w.Code)
		}
		return w
	}
	uploadPart := func(number int, body string) string {
		t.Helper()
		target := fmt.Sprintf("/bkt/k?uploadId=u&partNumber=%d", number)
		return send(h.uploadPartHandler, http.MethodPut, target, body, "", http.StatusOK).Header().Get("ETag")
	}

	const border = 5 << 20 // The smallest size for every part except the last
	first := strings.Repeat("0123456", border/7+1)[:border]
	const last = "the end"

	// Clients send parts in any order, and send a part again after an error
	uploadPart(2, "wrong")
	replaced := db.parts[2].FileID
	firstETag := uploadPart(1, first)
	lastETag := uploadPart(2, last)

	if exists, err := filesystem.GetInstance().IsExist(replaced); exists || err != nil {
		t.Errorf("the replaced part must be deleted, got exists %v, %v", exists, err)
	}

	send(h.completeMultipartUploadHandler, http.MethodPost, "/bkt/k?uploadId=u", "<CompleteMultipartUpload>"+
		"<Part><PartNumber>1</PartNumber><ETag>"+firstETag+"</ETag></Part>"+
		"<Part><PartNumber>2</PartNumber><ETag>"+lastETag+"</ETag></Part></CompleteMultipartUpload>", "", http.StatusOK)

	// S3 makes the ETag from the MD5 of each part, not from the whole file
	firstMD5, lastMD5 := md5.Sum([]byte(first)), md5.Sum([]byte(last))
	wantETag := fmt.Sprintf(`"%x-2"`, md5.Sum(append(firstMD5[:], lastMD5[:]...)))

	whole := first + last
	cases := []struct {
		rangeHeader, want string
		status            int
	}{
		{"", whole, http.StatusOK},
		{"bytes=0-9", whole[:10], http.StatusPartialContent},
		{fmt.Sprintf("bytes=%d-%d", border-3, border+2), whole[border-3 : border+3], http.StatusPartialContent}, // Both parts
		{fmt.Sprintf("bytes=%d-", border), last, http.StatusPartialContent},
		{"bytes=-3", "end", http.StatusPartialContent},
	}
	for _, c := range cases {
		w := send(h.getObjectHandler, http.MethodGet, "/bkt/k", "", c.rangeHeader, c.status)
		// The content is too long to print
		if w.Body.String() != c.want {
			t.Errorf("range %q: want %d matching bytes, got %d bytes that differ", c.rangeHeader, len(c.want), w.Body.Len())
		}
		if got := w.Header().Get("ETag"); got != wantETag {
			t.Errorf("range %q: want ETag %s, got %s", c.rangeHeader, wantETag, got)
		}
	}
}
