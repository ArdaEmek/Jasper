package database

import (
	"context"
	"errors"
	"testing"
)

// The second of two creates at the same time used to get an unknown Postgres error, which was answered as 500.
func TestCreateBucketTwiceAtOnce(t *testing.T) {
	s, _ := newTestDB(t)
	ctx := context.Background()

	first, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx)
	if _, err := first.Exec(ctx, "INSERT INTO buckets (name, owner_id, region) VALUES ('new', 1, 'us-east-1')"); err != nil {
		t.Fatal(err)
	}

	second := make(chan error, 1)
	go func() {
		_, err := s.CreateBucket(ctx, "new", 1, "us-east-1")
		second <- err
	}()

	waitForLock(t, s)
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-second; !errors.Is(err, ErrBucketExists) {
		t.Errorf("want ErrBucketExists, got %v", err)
	}
	if bucket, err := s.CreateBucket(ctx, "other", 1, "us-east-1"); err != nil || bucket.Name != "other" {
		t.Errorf("want bucket other, got %v, %v", bucket, err)
	}
}
