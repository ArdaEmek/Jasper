package utils

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"s3/internal/database"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestS3HandleError(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	badDigest := S3Error{Code: "BadDigest", Message: "damaged"}
	cases := []struct {
		err      error
		status   int
		code     string // Empty if nothing is answered
		isLogged bool
	}{
		{badDigest, http.StatusBadRequest, "BadDigest", false},
		{fmt.Errorf("save: %w", badDigest), http.StatusBadRequest, "BadDigest", false},
		{database.ErrNoSuchKey, http.StatusNotFound, "NoSuchKey", false},
		{ErrClientGone, http.StatusOK, "", false},
		{errors.New("disk is full"), http.StatusInternalServerError, "InternalError", true},
		// A name with %00 or broken UTF-8 used to be logged and answered with 500
		{&pgconn.PgError{Code: "22021"}, http.StatusBadRequest, "InvalidURI", false},
		{&pgconn.PgError{Code: "22P05"}, http.StatusBadRequest, "InvalidURI", false},
		{&pgconn.PgError{Code: "23505"}, http.StatusInternalServerError, "InternalError", true},
	}

	// The client is gone in all cases, a real problem must be logged anyway
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range cases {
		logs.Reset()
		w := httptest.NewRecorder()
		S3HandleError(w, httptest.NewRequestWithContext(ctx, http.MethodPut, "/bkt/k", nil), c.err)

		if w.Code != c.status || (c.code == "" && w.Body.Len() != 0) || !strings.Contains(w.Body.String(), c.code) {
			t.Errorf("%v: want %d %q, got %d %s", c.err, c.status, c.code, w.Code, w.Body)
		}
		if got := strings.Contains(logs.String(), c.err.Error()); got != c.isLogged {
			t.Errorf("%v: want logged %v, got %q", c.err, c.isLogged, logs.String())
		}
		if strings.Contains(w.Body.String(), "disk is full") {
			t.Errorf("the client must not see internal details, got %s", w.Body)
		}
	}
}
