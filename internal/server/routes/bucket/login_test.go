package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// loginDB remembers which signature check was used and answers it with user and err.
type loginDB struct {
	routeDB
	user  *database.User
	err   *database.AuthError
	check string
}

func (db *loginDB) ValidateHeaderAuth(context.Context, *http.Request) (*database.User, *database.ApiKey, *database.AuthError) {
	db.check = "header"
	return db.user, &database.ApiKey{UserId: 1, PermissionLevel: "read_write"}, db.err
}

func (db *loginDB) ValidatePresignedUrl(context.Context, *http.Request) (*database.User, *database.ApiKey, *database.AuthError) {
	db.check = "link"
	return db.user, &database.ApiKey{UserId: 1, PermissionLevel: "read_write"}, db.err
}

// Every route must check the login the same way, and do nothing if it is refused.
func TestLogin(t *testing.T) {
	routes := []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodPut, "/bkt"},
		{http.MethodDelete, "/bkt"},
		{http.MethodGet, "/bkt"},
		{http.MethodHead, "/bkt"},
		{http.MethodPut, "/bkt/k"},
		{http.MethodHead, "/bkt/k"},
	}
	user := &database.User{Id: 1}
	wrong := &database.AuthError{Code: "SignatureDoesNotMatch", Message: "wrong"}
	cases := []struct {
		header, query string
		user          *database.User
		err           *database.AuthError
		check, want   string // An empty want means the login is accepted
	}{
		{"", "", user, nil, "", "AccessDenied"},
		{"", "?X-Amz-Credential=x", user, nil, "", "AccessDenied"}, // A link without its signature
		{"x", "", user, nil, "header", ""},
		{"", "?X-Amz-Signature=x", user, nil, "link", ""},
		{"x", "?X-Amz-Signature=x", user, nil, "header", ""},
		{"x", "", nil, wrong, "header", "SignatureDoesNotMatch"},
		{"", "?X-Amz-Signature=x", nil, wrong, "link", "SignatureDoesNotMatch"},
		{"x", "", nil, nil, "header", "AccessDenied"},
	}

	for _, route := range routes {
		for _, c := range cases {
			if route.path == "/bkt/k" && route.method == http.MethodHead && c.header+c.query == "" {
				continue // Public files need no login, see public_read_test.go
			}

			db := &loginDB{user: c.user, err: c.err}
			r := httptest.NewRequest(route.method, "http://localhost"+route.path+c.query, strings.NewReader(""))
			if c.header != "" {
				r.Header.Set("Authorization", c.header)
			}

			w := httptest.NewRecorder()
			(&Handler{db: db}).ServeHTTP(w, r)

			name := route.method + " " + route.path + c.query + ", header " + c.header
			if db.check != c.check {
				t.Errorf("%s: want check %q, got %q", name, c.check, db.check)
			}
			if c.want == "" && w.Code == http.StatusForbidden {
				t.Errorf("%s: want the login accepted, got %s", name, w.Body)
			}
			if c.want != "" && (w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "<Code>"+c.want+"</Code>") || db.action != "") {
				t.Errorf("%s: want 403 %s and no action, got %d %q %s", name, c.want, w.Code, db.action, w.Body)
			}
		}
	}
}
