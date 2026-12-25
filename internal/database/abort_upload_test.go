package database

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// An abort during a completion used to return the files of the finished object, and they were deleted.
func TestAbortDuringComplete(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveMultipartUploadPart(ctx, "up", 1, "etag", 1, "part"); err != nil {
		t.Fatal(err)
	}

	// The same steps as CompleteMultipartUpload, stopped before the commit
	complete, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer complete.Rollback(ctx)
	if _, err := replaceObjectTx(ctx, complete, Object{
		ObjectId: "id", BucketId: bucketID, ObjectKey: "k", SizeBytes: 1, ContentType: "text/plain", ETag: "id",
	}, []ObjectSegment{{FileID: "part", Size: 1}}, &WriteCondition{}); err != nil {
		t.Fatal(err)
	}
	if _, err := complete.Exec(ctx, `DELETE FROM multipart_uploads WHERE upload_id = 'up'`); err != nil {
		t.Fatal(err)
	}

	var files []string
	aborted := make(chan error, 1)
	go func() {
		var err error
		files, err = s.DeleteMultipartUpload(ctx, "up")
		aborted <- err
	}()

	waitForLock(t, s)
	if err := complete.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-aborted; !errors.Is(err, ErrNoSuchUpload) || len(files) != 0 {
		t.Errorf("want ErrNoSuchUpload and no files, got %v and %q", err, files)
	}
}

func TestAbortMultipartUpload(t *testing.T) {
	s, _ := newTestDB(t)
	ctx := context.Background()
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"part1", "part2"} {
		if _, err := s.SaveMultipartUploadPart(ctx, "up", i+1, "etag", 1, id); err != nil {
			t.Fatal(err)
		}
	}

	files, err := s.DeleteMultipartUpload(ctx, "up")
	slices.Sort(files)
	if err != nil || !slices.Equal(files, []string{"part1", "part2"}) {
		t.Errorf("want both part files, got %q, %v", files, err)
	}
	if _, err := s.GetMultipartUpload(ctx, "up"); !errors.Is(err, ErrNoSuchUpload) {
		t.Errorf("want ErrNoSuchUpload, got %v", err)
	}
}

// A part that was still being sent when its upload was aborted used to end in 500 InternalError.
func TestSavePartAfterAbort(t *testing.T) {
	s, _ := newTestDB(t)
	ctx := context.Background()
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteMultipartUpload(ctx, "up"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SaveMultipartUploadPart(ctx, "up", 1, "etag", 1, "part"); !errors.Is(err, ErrNoSuchUpload) {
		t.Errorf("want ErrNoSuchUpload, got %v", err)
	}
}
