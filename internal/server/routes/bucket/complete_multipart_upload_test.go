package bucket

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// An empty part list used to replace the object with 0 bytes and delete every part.
func TestCompleteMultipartUploadWithoutParts(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/bkt/k?uploadId=u",
		strings.NewReader("<CompleteMultipartUpload></CompleteMultipartUpload>"))
	w := httptest.NewRecorder()

	(&Handler{}).completeMultipartUploadHandler(w, r)

	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>MalformedXML</Code>") {
		t.Fatalf("want 400 MalformedXML, got %d %s", w.Code, w.Body)
	}
}

type locationDB struct{ conditionDB }

func (locationDB) GetMultipartUpload(context.Context, string) (*database.MultipartUpload, error) {
	return &database.MultipartUpload{BucketName: "bkt", ObjectKey: "my photos/a?b.jpg", UserID: 1}, nil
}

// The address always started with http:// and the name wasn't encoded, so the link was broken.
func TestCompleteMultipartUploadLocation(t *testing.T) {
	cases := []struct {
		tls             *tls.ConnectionState
		forwardedProto  string
		wantStartOfLink string
	}{
		{nil, "", "http://"},
		{nil, "http", "http://"},
		{nil, "https", "https://"},
		{&tls.ConnectionState{}, "", "https://"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "http://s3.example.com/bkt/k?uploadId=u",
			strings.NewReader("<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"+partETag+"</ETag></Part></CompleteMultipartUpload>"))
		r.SetPathValue("key", "my photos/a?b.jpg")
		r.TLS = c.tls
		r.Header.Set("X-Forwarded-Proto", c.forwardedProto)
		ctx := context.WithValue(r.Context(), "bucket", &database.Bucket{Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

		w := httptest.NewRecorder()
		(&Handler{db: locationDB{}}).completeMultipartUploadHandler(w, r.WithContext(ctx))
		want := "<Location>" + c.wantStartOfLink + "s3.example.com/bkt/my%20photos/a%3Fb.jpg</Location>"
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("TLS %v, X-Forwarded-Proto %q: want 200 %s, got %d %s", c.tls != nil, c.forwardedProto, want, w.Code, w.Body)
		}
	}
}
