package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// Unsupported operations used to run as a plain PUT, DELETE or GET, and could destroy the object or bucket.
func TestUnsupportedOperations(t *testing.T) {
	h := &Handler{}
	cases := []struct {
		method, url, key, header string
		want                     int
	}{
		{http.MethodDelete, "/bkt/k?acl", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt?acl", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?acl", "", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?acl&versionId=old", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?acl", "k", "X-Amz-Grant-Read", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Copy-Source", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", "k", "X-Amz-Copy-Source", http.StatusNotImplemented},
		// The JavaScript SDK puts the copy source in the link, this used to replace the object with an empty one.
		{http.MethodPut, "/bkt/k?x-amz-copy-source=%2Fbkt%2Fother", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?partNumber=1&uploadId=u&x-amz-copy-source=%2Fbkt%2Fother", "k", "", http.StatusNotImplemented},
		// These used to be ignored, so the client thought the file was encrypted, locked or tagged.
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Server-Side-Encryption", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Server-Side-Encryption-Customer-Key", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Object-Lock-Mode", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?x-amz-object-lock-mode=COMPLIANCE", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Tagging", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Grant-Read", http.StatusNotImplemented},
		{http.MethodPost, "/bkt/k?uploads", "k", "X-Amz-Server-Side-Encryption", http.StatusNotImplemented},
		{http.MethodPut, "/bkt?versioning", "", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt?policy", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?policy", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?uploads", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt?versions", "", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt/k?tagging", "k", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt/k?attributes", "k", "", http.StatusNotImplemented},
		// These used to replace or delete the current file, or to promise a lock that doesn't exist.
		{http.MethodDelete, "/bkt/k?versionId=old", "k", "", http.StatusNotImplemented},
		{http.MethodGet, "/bkt/k?versionId=old", "k", "", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k?renameObject", "k", "X-Amz-Rename-Source", http.StatusNotImplemented},
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Write-Offset-Bytes", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt/k", "k", "X-Amz-If-Match-Last-Modified-Time", http.StatusNotImplemented},
		{http.MethodPut, "/bkt", "", "X-Amz-Bucket-Object-Lock-Enabled", http.StatusNotImplemented},
		// These only remove a setting, but used to delete the whole bucket if it was empty.
		{http.MethodDelete, "/bkt?metadataTable", "", "", http.StatusNotImplemented},
		{http.MethodDelete, "/bkt?metadataConfiguration", "", "", http.StatusNotImplemented},
		// Supported: gets past the guard, then fails auth because the request is unsigned.
		{http.MethodPut, "/bkt/k?x-amz-acl=public-read", "k", "", http.StatusForbidden},
		{http.MethodPut, "/bkt/k?acl", "k", "", http.StatusForbidden},
		{http.MethodGet, "/bkt/k?acl", "k", "", http.StatusForbidden}, // Also for public files, only the owner sees the ACL
		{http.MethodPut, "/bkt/k", "k", "X-Amz-Meta-Color", http.StatusForbidden},
		{http.MethodPost, "/bkt/k?uploads", "k", "", http.StatusForbidden},
		{http.MethodDelete, "/bkt/k", "k", "", http.StatusForbidden},
		{http.MethodGet, "/bkt?list-type=2", "", "", http.StatusForbidden},
		{http.MethodGet, "/bkt?location", "", "", http.StatusForbidden},
		{http.MethodGet, "/bkt/k?uploadId=u", "k", "", http.StatusForbidden},
	}

	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.url, nil)
		r.SetPathValue("bucket", "bkt")
		r.SetPathValue("key", c.key)
		if c.header != "" {
			r.Header.Set(c.header, "value")
		}

		w := httptest.NewRecorder()
		switch c.method {
		case http.MethodPut:
			h.putRouter(w, r)
		case http.MethodPost:
			h.postRouter(w, r)
		case http.MethodDelete:
			h.deleteRouter(w, r)
		default:
			h.getRouter(w, r)
		}
		if w.Code != c.want {
			t.Errorf("%s %s (header %q): want %d, got %d", c.method, c.url, c.header, c.want, w.Code)
		}
	}
}

type noUploadDB struct{ routeDB }

func (*noUploadDB) GetMultipartUpload(context.Context, string) (*database.MultipartUpload, error) {
	return nil, database.ErrNoSuchUpload
}

// A part with a forgotten parameter used to be saved as the whole file.
func TestIncompletePartUpload(t *testing.T) {
	cases := []struct {
		query string
		want  int
	}{
		{"uploadId=u", http.StatusBadRequest},
		{"partNumber=1", http.StatusNotFound},
	}

	for _, c := range cases {
		db := &noUploadDB{}
		r := httptest.NewRequest(http.MethodPut, "/bkt/k?"+c.query, strings.NewReader("part"))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

		w := httptest.NewRecorder()
		(&Handler{db: db}).ServeHTTP(w, r)
		if w.Code != c.want || db.action != "" {
			t.Errorf("%s: want %d and no action, got %d %q", c.query, c.want, w.Code, db.action)
		}
	}
}

// The version and the date used to be ignored, so the current file was deleted.
func TestDeleteObjectsUnsupportedFields(t *testing.T) {
	body := `<Delete>
		<Object><Key>normal</Key></Object>
		<Object><Key>version</Key><VersionId>old</VersionId></Object>
		<Object><Key>date</Key><LastModifiedTime>Wed, 01 Jan 2020 00:00:00 GMT</LastModifiedTime></Object>
	</Delete>`
	db := &routeDB{}
	r := httptest.NewRequest(http.MethodPost, "/bkt?delete", strings.NewReader(body))
	r.Header.Set("Authorization", "x")
	r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

	w := httptest.NewRecorder()
	(&Handler{db: db}).ServeHTTP(w, r)

	// "normal" comes first, so any later delete would replace the action
	if w.Code != http.StatusOK || db.action != "delete normal" {
		t.Errorf("want 200 and only normal deleted, got %d %q", w.Code, db.action)
	}
	for _, want := range []string{"<Deleted><Key>normal</Key></Deleted>", "<Error><Key>version</Key><Code>NotImplemented</Code>", "<Error><Key>date</Key><Code>NotImplemented</Code>"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("want %s, got %s", want, w.Body)
		}
	}
}

func TestGetBucketLocation(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/bkt?location", nil)
	r.SetPathValue("bucket", "bkt")
	r.Header.Set("Authorization", "owner")

	w := httptest.NewRecorder()
	(&Handler{db: publicReadDB{}}).getRouter(w, r)
	want := `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`
	if w.Code != http.StatusOK || !strings.HasSuffix(w.Body.String(), want) {
		t.Errorf("want 200 %s, got %d %s", want, w.Code, w.Body)
	}
}
