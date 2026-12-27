package bucket

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"s3/internal/database"
	"s3/internal/filesystem"
	"slices"
	"strings"
	"testing"
)

// filesDB tells the handlers that the files old1 and old2 are no longer needed. With an error, they still are.
type filesDB struct {
	routeDB
	err error
}

func (db *filesDB) ReplaceObject(context.Context, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, error) {
	return []string{"old1", "old2"}, db.err
}

func (db *filesDB) SaveMultipartUploadPart(context.Context, string, int, string, int64, string) (*string, error) {
	old := "old1"
	return &old, db.err
}

func (db *filesDB) ListMultipartUploadParts(context.Context, string, int, int) ([]database.MultipartUploadPart, error) {
	return []database.MultipartUploadPart{{PartNumber: 1, ETag: partETag, Size: 1, FileID: "used"}}, nil
}

func (db *filesDB) CompleteMultipartUpload(context.Context, string, map[int]string, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, []string, error) {
	return []string{"old1"}, []string{"old2"}, db.err
}

func (db *filesDB) DeleteMultipartUpload(context.Context, string) ([]string, error) {
	return []string{"old1", "old2"}, db.err
}

func (db *filesDB) DeleteObject(context.Context, string) ([]string, error) {
	return []string{"old1", "old2"}, db.err
}

// Leftover files fill the disk and a wrongly deleted file is lost, but no test noticed either of them.
func TestStoredFiles(t *testing.T) {
	const completeBody = "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + partETag + "</ETag></Part></CompleteMultipartUpload>"
	cases := []struct {
		name, method, path, body string
		want                     string // Files on disk afterwards
	}{
		{"upload", http.MethodPut, "/bkt/k", "a", "new used"},
		{"upload part", http.MethodPut, "/bkt/k?partNumber=1&uploadId=u", "a", "new old2 used"},
		{"complete", http.MethodPost, "/bkt/k?uploadId=u", completeBody, "used"},
		{"abort", http.MethodDelete, "/bkt/k?uploadId=u", "", "used"},
		{"delete", http.MethodDelete, "/bkt/k", "", "used"},
		{"delete many", http.MethodPost, "/bkt?delete", "<Delete><Object><Key>k</Key></Object></Delete>", "used"},
	}

	dir := filesystem.GetInstance().GetWorkingDir()
	list := func() (names []string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}

	ownFiles := []string{"old1", "old2", "used"}
	defer func() { _ = filesystem.GetInstance().DeleteFiles(ownFiles) }()

	for _, c := range cases {
		for _, dbErr := range []error{nil, errors.New("connection lost")} {
			for _, name := range ownFiles {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("a"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := list()

			r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			r.Header.Set("Authorization", "x")
			r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
			w := httptest.NewRecorder()
			(&Handler{db: &filesDB{err: dbErr}}).ServeHTTP(w, r)
			if hasFailed := strings.Contains(w.Body.String(), "InternalError"); hasFailed != (dbErr != nil) {
				t.Errorf("%s, database error %v: got %d %s", c.name, dbErr, w.Code, w.Body)
			}

			var files []string
			for _, name := range list() {
				if !slices.Contains(before, name) {
					files = append(files, "new")
				} else if slices.Contains(ownFiles, name) {
					files = append(files, name)
				}
			}
			slices.Sort(files)

			want := c.want
			if dbErr != nil {
				want = "old1 old2 used"
			}
			if got := strings.Join(files, " "); got != want {
				t.Errorf("%s, database error %v: want files %q, got %q", c.name, dbErr, want, got)
			}
		}
	}
}
