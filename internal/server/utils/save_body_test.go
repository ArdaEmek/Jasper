package utils

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"s3/internal/filesystem"
	"strings"
	"testing"
)

type brokenStorage struct{ filesystem.FileManager }

func (brokenStorage) WriteFile(string) (*filesystem.FileWriter, error) {
	return nil, errors.New("disk is read-only")
}

// The client got a 500, but the log was empty.
func TestStorageErrorIsLogged(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/bkt/k", strings.NewReader("a"))
	saved, err := SaveBody(w, r, brokenStorage{})
	S3HandleError(w, r, err)
	if saved != nil || w.Code != http.StatusInternalServerError || !strings.Contains(logs.String(), "disk is read-only") {
		t.Errorf("want 500 and the reason in the log, got %d %q", w.Code, logs.String())
	}
}
