package server

import (
	"context"
	"os"
	"path/filepath"
	"s3/internal/database"
	"s3/internal/filesystem"
	"testing"
)

// expiredDB has two expired uploads, but "finished" is completed before it can be deleted.
type expiredDB struct{ database.Service }

func (expiredDB) ListExpiredUploads(context.Context) ([]string, error) {
	return []string{"finished", "expired"}, nil
}

func (expiredDB) DeleteMultipartUpload(_ context.Context, uploadID string) ([]string, error) {
	if uploadID == "finished" {
		return nil, database.ErrNoSuchUpload
	}
	return []string{"part1", "part2"}, nil
}

// Uploads that were never finished used to stay on disk forever.
func TestDeleteExpiredUploads(t *testing.T) {
	dir := t.TempDir()
	fm, err := filesystem.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"part1", "part2", "other"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}

	(&Server{db: expiredDB{}, fm: fm}).deleteExpiredUploads()

	for name, want := range map[string]bool{"part1": false, "part2": false, "other": true} {
		if exists, err := fm.IsExist(name); exists != want || err != nil {
			t.Errorf("%s: want exists %v, got %v, %v", name, want, exists, err)
		}
	}
}
