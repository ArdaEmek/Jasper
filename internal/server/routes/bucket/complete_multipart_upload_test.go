package bucket

import (
	"net/http"
	"net/http/httptest"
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
