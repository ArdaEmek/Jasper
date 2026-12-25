package bucket

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"s3/internal/database"
	"s3/internal/filesystem"
	"testing"
	"testing/iotest"
)

// A client that disconnects during an upload is normal, so it gets no answer, no log line and leaves no file.
func TestClientGoneDuringUpload(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	dir := filesystem.GetInstance().GetWorkingDir()
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	h := &Handler{db: stubDB{}}
	handlers := map[string]http.HandlerFunc{"PutObject": h.putObjectHandler, "UploadPart": h.uploadPartHandler}
	for name, handler := range handlers {
		r := httptest.NewRequest(http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", iotest.ErrReader(io.ErrClosedPipe))
		r.SetPathValue("key", "k")
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		ctx = context.WithValue(ctx, "bucket", &database.Bucket{Name: "bkt"})
		ctx = context.WithValue(ctx, "user", &database.User{Id: 1})

		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		if w.Body.Len() != 0 || logs.Len() != 0 {
			t.Errorf("%s: want no answer and no log, got %q and %q", name, w.Body, logs.String())
		}
	}

	after, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("want %d files, got %d", len(before), len(after))
	}
}
