package database

import (
	"context"
	"slices"
	"testing"
)

func TestListExpiredUploads(t *testing.T) {
	s, _ := newTestDB(t)
	ctx := context.Background()
	savePart := func(uploadID string, number int, fileID string) {
		t.Helper()
		if _, err := s.SaveMultipartUploadPart(ctx, uploadID, number, "etag", 1, fileID); err != nil {
			t.Fatal(err)
		}
	}

	for _, id := range []string{"new", "old", "old without parts", "old with a new part", "old with a part sent again"} {
		if err := s.CreateMultipartUpload(ctx, id, "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
			t.Fatal(err)
		}
		if id != "old without parts" {
			savePart(id, 1, id)
		}
	}
	for _, table := range []string{"multipart_uploads", "multipart_upload_parts"} {
		if _, err := s.db.Exec(ctx, "UPDATE "+table+" SET created_at = NOW() - INTERVAL '25 hours' WHERE upload_id LIKE 'old%'"); err != nil {
			t.Fatal(err)
		}
	}
	savePart("old with a new part", 2, "new part")
	savePart("old with a part sent again", 1, "sent again")

	got, err := s.ListExpiredUploads(ctx)
	slices.Sort(got)
	if want := []string{"old", "old without parts"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("want %q, got %q, %v", want, got, err)
	}
}

// Two uploads of the same part at once used to return the same old file twice, so one new file was never deleted.
func TestSavePartTwiceAtOnce(t *testing.T) {
	s, _ := newTestDB(t)
	ctx := context.Background()
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}

	// Holds the part, so the uploads below wait and run one after the other
	tx, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO multipart_upload_parts (upload_id, part_number, etag, size, file_id)
		VALUES ('up', 1, 'etag', 1, 'first')`); err != nil {
		t.Fatal(err)
	}

	type result struct {
		old *string
		err error
	}
	done := make(chan result, 2)
	for _, fileID := range []string{"second", "third"} {
		go func() {
			old, err := s.SaveMultipartUploadPart(ctx, "up", 1, "etag", 1, fileID)
			done <- result{old, err}
		}()
	}
	waitForLock(t, s)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var files []string // The replaced files and the one still in use
	for range 2 {
		r := <-done
		if r.err != nil || r.old == nil {
			t.Fatalf("want a replaced file, got %v, %v", r.old, r.err)
		}
		files = append(files, *r.old)
	}
	parts, err := s.ListMultipartUploadParts(ctx, "up", 0, 10)
	if err != nil || len(parts) != 1 {
		t.Fatalf("want 1 part, got %v, %v", parts, err)
	}
	files = append(files, parts[0].FileID)

	slices.Sort(files)
	if want := []string{"first", "second", "third"}; !slices.Equal(files, want) {
		t.Errorf("want every file replaced or in use %q, got %q", want, files)
	}
}
