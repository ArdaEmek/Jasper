package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

type aclDB struct {
	publicReadDB
	action string
}

func (db *aclDB) SetObjectAcl(_ context.Context, _ int, key string, isPublic bool) error {
	if key == "missing" {
		return database.ErrNoSuchKey
	}

	db.action = key + " private"
	if isPublic {
		db.action = key + " public"
	}
	return nil
}

func TestPutObjectAcl(t *testing.T) {
	cases := []struct {
		auth, path, acl, body string
		status                int
		want                  string // The change in the database, empty if nothing may change
	}{
		{"owner", "/bkt/k?acl", "public-read", "", http.StatusOK, "k public"},
		{"owner", "/bkt/k?acl", "private", "", http.StatusOK, "k private"},
		{"owner", "/bkt/k?acl", "bucket-owner-full-control", "", http.StatusOK, "k private"},
		{"owner", "/bkt/k?acl&x-amz-acl=public-read", "", "", http.StatusOK, "k public"},
		{"owner", "/bkt/missing?acl", "public-read", "", http.StatusNotFound, ""},
		{"owner", "/bkt/k?acl", "authenticated-read", "", http.StatusNotImplemented, ""},
		{"owner", "/bkt/k?acl", "", "<AccessControlPolicy></AccessControlPolicy>", http.StatusNotImplemented, ""}, // Must not count as private
		{"other", "/bkt/k?acl", "public-read", "", http.StatusForbidden, ""},
	}

	for _, c := range cases {
		db := &aclDB{}
		r := httptest.NewRequest(http.MethodPut, c.path, strings.NewReader(c.body))
		r.Header.Set("Authorization", c.auth)
		if c.acl != "" {
			r.Header.Set("X-Amz-Acl", c.acl)
		}

		w := httptest.NewRecorder()
		(&Handler{db: db}).ServeHTTP(w, r)
		if w.Code != c.status || db.action != c.want {
			t.Errorf("%s, %s, ACL %q: want %d %q, got %d %q", c.auth, c.path, c.acl, c.status, c.want, w.Code, db.action)
		}
	}
}

func TestGetObjectAcl(t *testing.T) {
	const (
		start    = `<AccessControlPolicy xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Owner><ID>1</ID><DisplayName></DisplayName></Owner><AccessControlList>`
		owner    = `<Grant><Grantee xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="CanonicalUser"><ID>1</ID></Grantee><Permission>FULL_CONTROL</Permission></Grant>`
		everyone = `<Grant><Grantee xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="Group"><URI>http://acs.amazonaws.com/groups/global/AllUsers</URI></Grantee><Permission>READ</Permission></Grant>`
		end      = `</AccessControlList></AccessControlPolicy>`
	)
	cases := []struct {
		auth, key string
		status    int
		want      string
	}{
		{"owner", "private", http.StatusOK, start + owner + end},
		{"owner", "public", http.StatusOK, start + owner + everyone + end},
		{"owner", "missing", http.StatusNotFound, "<Code>NoSuchKey</Code>"},
		{"other", "public", http.StatusForbidden, "<Code>AccessDenied</Code>"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/bkt/"+c.key+"?acl", nil)
		r.Header.Set("Authorization", c.auth)

		w := httptest.NewRecorder()
		(&Handler{db: &aclDB{}}).ServeHTTP(w, r)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s, %s file: want %d %s, got %d %s", c.auth, c.key, c.status, c.want, w.Code, w.Body)
		}
	}
}
