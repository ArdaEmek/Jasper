package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// newUpload creates the object "old" at the key k and an upload to the same key with the parts a, b and c.
func newUpload(t *testing.T, s *service, bucketID int) {
	t.Helper()
	ctx := context.Background()
	if err := putObject(s, bucketID, "k", "old", WriteCondition{}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	for i, fileID := range []string{"a", "b", "c"} {
		if _, err := s.SaveMultipartUploadPart(ctx, "up", i+1, "etag", 1, fileID); err != nil {
			t.Fatal(err)
		}
	}
}

// These rules always worked, but deleting them didn't break any test.
func TestCompleteMultipartUpload(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	newUpload(t, s, bucketID)

	// A refused step must change nothing, or the last one can't work
	steps := []struct {
		name, uploadID string
		used           map[int]string
		size           int64
		want           string // Error text
	}{
		{"unknown upload", "other", map[int]string{1: "a", 3: "c"}, 2, ErrNoSuchUpload.Error()},
		{"part sent again meanwhile", "up", map[int]string{1: "a", 3: "older"}, 2, ErrPartsChanged.Error()},
		{"missing part", "up", map[int]string{1: "a", 3: "c", 4: "d"}, 2, ErrPartsChanged.Error()},
		{"wrong size", "up", map[int]string{1: "a", 3: "c"}, 3, "segment sizes (2) do not match object size (3)"},
		{"right", "up", map[int]string{1: "a", 3: "c"}, 2, "<nil>"},
		{"finished upload", "up", map[int]string{1: "a", 3: "c"}, 2, ErrNoSuchUpload.Error()},
	}
	for _, step := range steps {
		oldFiles, unused, err := s.CompleteMultipartUpload(ctx, step.uploadID, step.used, Object{
			ObjectId: "new", BucketId: bucketID, ObjectKey: "k", SizeBytes: step.size, ContentType: "text/plain", ETag: "new",
		}, []ObjectSegment{{FileID: "a", Size: 1}, {FileID: "c", Size: 1, Start: 1}}, &WriteCondition{})
		if got := fmt.Sprint(err); got != step.want {
			t.Errorf("%s: want %s, got %s", step.name, step.want, got)
		}

		// The caller deletes these files
		var wantOld, wantUnused []string
		if step.want == "<nil>" {
			wantOld, wantUnused = []string{"old"}, []string{"b"}
		}
		if !slices.Equal(oldFiles, wantOld) || !slices.Equal(unused, wantUnused) {
			t.Errorf("%s: want old files %q and unused %q, got %q and %q", step.name, wantOld, wantUnused, oldFiles, unused)
		}
	}

	segs, err := s.GetObjectSegments(ctx, "new")
	if want := []ObjectSegment{{FileID: "a", Size: 1}, {FileID: "c", Size: 1, Start: 1}}; err != nil || !slices.Equal(segs, want) {
		t.Errorf("want %v, got %v, %v", want, segs, err)
	}
}

// A part saved during the completion would stay on disk forever, or take away a file the object needs.
func TestSavePartDuringComplete(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	newUpload(t, s, bucketID)

	// Another upload to the same key, so the completion stops after it checked the parts
	other, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback(ctx)
	if _, err := replaceObjectTx(ctx, other, Object{ObjectId: "other", BucketId: bucketID, ObjectKey: "k"}, nil, &WriteCondition{}); err != nil {
		t.Fatal(err)
	}

	completed := make(chan error, 1)
	go func() {
		_, _, err := s.CompleteMultipartUpload(ctx, "up", map[int]string{1: "a", 2: "b", 3: "c"}, Object{
			ObjectId: "new", BucketId: bucketID, ObjectKey: "k", SizeBytes: 3, ContentType: "text/plain", ETag: "new",
		}, []ObjectSegment{{FileID: "a", Size: 1}, {FileID: "b", Size: 1, Start: 1}, {FileID: "c", Size: 1, Start: 2}}, &WriteCondition{})
		completed <- err
	}()
	waitForLock(t, s)

	for _, number := range []int{1, 4} {
		saveCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		if _, err := s.SaveMultipartUploadPart(saveCtx, "up", number, "etag", 1, "late"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("part %d: want it to wait for the completion, got %v", number, err)
		}
		cancel()
	}

	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-completed; err != nil {
		t.Error(err)
	}
}
