package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

type checkedObjectDB struct{ routeDB }

func (*checkedObjectDB) GetObjectByKey(_ context.Context, _ int, key string) (*database.Object, error) {
	return &database.Object{ObjectId: "checked", ObjectKey: key, ETag: "a", SizeBytes: 1}, nil
}

// Both used to delete by key, which could already belong to a newer upload.
func TestDeleteCheckedObject(t *testing.T) {
	object := func(fields string) string { return "<Object><Key>k</Key>" + fields + "</Object>" }
	cases := []struct {
		name, method, path, ifMatch, body string
		status                            int
		want                              string
	}{
		{"single", http.MethodDelete, "/bkt/k", "", "", http.StatusNoContent, "delete checked"},
		{"single, right etag", http.MethodDelete, "/bkt/k", `"a"`, "", http.StatusNoContent, "delete checked"},
		{"single, any etag", http.MethodDelete, "/bkt/k", "*", "", http.StatusNoContent, "delete checked"}, // * used to be refused
		{"single, wrong etag", http.MethodDelete, "/bkt/k", `"b"`, "", http.StatusPreconditionFailed, ""},
		{"multi", http.MethodPost, "/bkt?delete", "", object(""), http.StatusOK, "delete checked"},
		{"multi, right etag and size", http.MethodPost, "/bkt?delete", "", object("<ETag>a</ETag><Size>1</Size>"), http.StatusOK, "delete checked"},
		{"multi, any etag", http.MethodPost, "/bkt?delete", "", object("<ETag>*</ETag>"), http.StatusOK, "delete checked"},
		{"multi, wrong etag", http.MethodPost, "/bkt?delete", "", object("<ETag>b</ETag>"), http.StatusOK, ""},
		{"multi, wrong size", http.MethodPost, "/bkt?delete", "", object("<Size>2</Size>"), http.StatusOK, ""},

		// There used to be no limit
		{"1000 keys", http.MethodPost, "/bkt?delete", "", strings.Repeat(object(""), 1000), http.StatusOK, "delete checked"},
		{"1001 keys", http.MethodPost, "/bkt?delete", "", strings.Repeat(object(""), 1001), http.StatusBadRequest, ""},
	}

	for _, c := range cases {
		db := &checkedObjectDB{}
		r := httptest.NewRequest(c.method, c.path, strings.NewReader("<Delete>"+c.body+"</Delete>"))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
		if c.ifMatch != "" {
			r.Header.Set("If-Match", c.ifMatch)
		}

		w := httptest.NewRecorder()
		(&Handler{db: db}).ServeHTTP(w, r)
		if w.Code != c.status || db.action != c.want {
			t.Errorf("%s: want %d %q, got %d %q", c.name, c.status, c.want, w.Code, db.action)
		}
	}
}

type missingObjectDB struct{ routeDB }

func (*missingObjectDB) GetObjectByKey(context.Context, int, string) (*database.Object, error) {
	return nil, nil
}

// A missing file was reported as deleted, even if the client asked to delete it only if it exists.
func TestDeleteMissingObject(t *testing.T) {
	cases := []struct{ fields, want string }{
		{"", "<Deleted><Key>k</Key></Deleted>"},
		{"<ETag>*</ETag>", "<Code>PreconditionFailed</Code>"},
		{"<ETag>a</ETag>", "<Code>PreconditionFailed</Code>"},
		{"<Size>1</Size>", "<Code>PreconditionFailed</Code>"},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/bkt?delete", strings.NewReader("<Delete><Object><Key>k</Key>"+c.fields+"</Object></Delete>"))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

		w := httptest.NewRecorder()
		(&Handler{db: &missingObjectDB{}}).ServeHTTP(w, r)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%q: want 200 %s, got %d %s", c.fields, c.want, w.Code, w.Body)
		}
	}
}
