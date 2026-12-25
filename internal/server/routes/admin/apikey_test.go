package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

type keyDB struct {
	database.Service
	created bool
}

func (db *keyDB) CreateApiKey(_ context.Context, userId int, permissionLevel string) (*database.ApiKey, error) {
	db.created = true
	return &database.ApiKey{Id: 1, UserId: userId, PermissionLevel: permissionLevel}, nil
}

// A wrong permission name used to create a key that was refused everywhere.
func TestCreateApiKeyPermission(t *testing.T) {
	cases := []struct {
		level string
		want  int
	}{
		{"read", http.StatusCreated},
		{"write", http.StatusCreated},
		{"read_write", http.StatusCreated},
		{"full_access", http.StatusCreated},
		{"read_only", http.StatusBadRequest},
		{"Read", http.StatusBadRequest},
		{"", http.StatusBadRequest},
	}

	for _, c := range cases {
		db := &keyDB{}
		r := httptest.NewRequest(http.MethodPost, "/admin/apikey", strings.NewReader(`{"user_id": 1, "permission_level": "`+c.level+`"}`))

		w := httptest.NewRecorder()
		(&Handler{db: db}).apikeyPOST(w, r)
		if w.Code != c.want || db.created != (c.want == http.StatusCreated) {
			t.Errorf("%q: want %d, got %d, created %v", c.level, c.want, w.Code, db.created)
		}
	}
}
