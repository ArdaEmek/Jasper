package bucket

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// signedBodyDB remembers if a handler changed something
type signedBodyDB struct {
	conditionDB
	changed bool
}

func (db *signedBodyDB) ReplaceObject(context.Context, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, error) {
	db.changed = true
	return nil, nil
}

func (db *signedBodyDB) SaveMultipartUploadPart(context.Context, string, int, string, int64, string) (*string, error) {
	db.changed = true
	return nil, nil
}

func (db *signedBodyDB) CompleteMultipartUpload(context.Context, string, map[int]string, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, []string, error) {
	db.changed = true
	return nil, nil, nil
}

func (db *signedBodyDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return &database.Object{}, nil
}

func (db *signedBodyDB) DeleteObject(context.Context, int, string) ([]string, error) {
	db.changed = true
	return nil, nil
}

// The signed SHA-256 was never compared with the body, so an upload or delete list that was changed on the way was accepted.
func TestSignedBodyHash(t *testing.T) {
	db := &signedBodyDB{}
	h := &Handler{db: db}
	handlers := []struct {
		name, body string
		handler    http.HandlerFunc
	}{
		{"PutObject", "a", h.putObjectHandler},
		{"UploadPart", "a", h.uploadPartHandler},
		{"DeleteObjects", "<Delete><Object><Key>k</Key></Object></Delete>", h.delObjectsHandler},
		{"CompleteMultipartUpload", "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + partETag +
			"</ETag></Part></CompleteMultipartUpload>", h.completeMultipartUploadHandler},
	}

	for _, target := range handlers {
		sum := sha256.Sum256([]byte(target.body))
		right := hex.EncodeToString(sum[:])
		cases := []struct {
			name, hash string
			want       int
		}{
			{"right hash", right, http.StatusOK},
			{"right hash in capitals", strings.ToUpper(right), http.StatusOK},
			{"wrong hash", strings.Repeat("0", 64), http.StatusBadRequest},
			{"no hash", "", http.StatusBadRequest}, // The signature then says that the body is empty
			{"body not signed", "UNSIGNED-PAYLOAD", http.StatusOK},
		}

		for _, c := range cases {
			r := httptest.NewRequest(http.MethodPost, "/bkt/k?partNumber=1&uploadId=u&delete", strings.NewReader(target.body))
			r.SetPathValue("key", "k")
			r.Header.Set("Authorization", "AWS4-HMAC-SHA256")
			if c.hash != "" {
				r.Header.Set("X-Amz-Content-Sha256", c.hash)
			}
			ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
			ctx = context.WithValue(ctx, "user", &database.User{Id: 1})
			ctx = context.WithValue(ctx, "apiKey", &database.ApiKey{PermissionLevel: "full_access"})

			db.changed = false
			w := httptest.NewRecorder()
			target.handler(w, r.WithContext(ctx))
			isAccepted := c.want == http.StatusOK
			if w.Code != c.want || db.changed != isAccepted ||
				(!isAccepted && !strings.Contains(w.Body.String(), "<Code>XAmzContentSHA256Mismatch</Code>")) {
				t.Errorf("%s, %s: want %d, got %d, data changed: %v, answer: %s", target.name, c.name, c.want, w.Code, db.changed, w.Body)
			}
		}
	}
}
