package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// newTestDB applies all migrations to a schema of its own and returns it with one empty bucket.
// It doesn't use New(), because TestClose closes that shared connection.
func newTestDB(t *testing.T) (*service, int) {
	t.Helper()
	ctx := context.Background()
	name := strings.ToLower(t.Name())

	pool, err := pgxpool.New(ctx, fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable&search_path=%s",
		username, password, host, port, database, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+name+" CASCADE")
		pool.Close()
	})
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob("../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(content), "-- migrate:down")
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}

	var bucketID int
	if err := pool.QueryRow(ctx, `
		WITH u AS (INSERT INTO users (name) VALUES ('user') RETURNING id)
		INSERT INTO buckets (name, owner_id, region) SELECT 'bkt', id, 'us-east-1' FROM u RETURNING id`).Scan(&bucketID); err != nil {
		t.Fatal(err)
	}
	return &service{db: pool}, bucketID
}

// putObject saves a one-byte object, using id as its object ID, file ID and ETag.
func putObject(s *service, bucketID int, key, id string, cond WriteCondition) error {
	_, err := s.ReplaceObject(context.Background(), Object{
		ObjectId: id, BucketId: bucketID, ObjectKey: key, SizeBytes: 1, ContentType: "text/plain", ETag: id,
	}, []ObjectSegment{{FileID: id, Size: 1}}, &cond)
	return err
}

// waitForLock returns once a query is blocked by another transaction, so races run in a fixed order.
func waitForLock(t *testing.T, s *service) {
	t.Helper()
	for range 1000 {
		var waiting bool
		if err := s.db.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no query was blocked within 10 seconds")
}

// _, % and \ in a prefix used to act as LIKE wildcards, so a recursive delete could hit other keys.
func TestListObjectsPrefix(t *testing.T) {
	s, bucketID := newTestDB(t)
	for i, key := range []string{"user_1/a", "userA1/a", "100%/a", "100x/a", `b\c`, "bXc"} {
		if err := putObject(s, bucketID, key, fmt.Sprintf("id%d", i), WriteCondition{}); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		prefix  string
		maxKeys int
		want    []string
	}{
		{"user_1/", 100, []string{"user_1/a"}},
		{"100%/", 100, []string{"100%/a"}},
		{`b\`, 100, []string{`b\c`}},
		{"nope", 100, nil},
		{"", 100, []string{"100%/a", "100x/a", "bXc", `b\c`, "userA1/a", "user_1/a"}},
		{"", 0, nil}, // used to panic
	}
	for _, c := range cases {
		res, err := s.ListObjectsV2(context.Background(), bucketID, c.prefix, "", "", "", c.maxKeys)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range res.Objects {
			got = append(got, o.ObjectKey)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("prefix %q, max %d: want %q, got %q", c.prefix, c.maxKeys, c.want, got)
		}
	}
}

// The delimiter used to be ignored, so clients saw every file in one long list instead of folders.
func TestListObjectsDelimiter(t *testing.T) {
	s, bucketID := newTestDB(t)
	keys := []string{
		"a.txt", "photos/", "photos/2006/1", "photos/2006/2", "photos/2006/3", "photos/2006/4", "photos/2006/5", "photos/cat.jpg",
		"videos/1", "videos/" + lastChar + "1", "videos/" + lastChar + "2", "z.txt", // Names after lastChar are still in the folder
	}
	for i, key := range keys {
		if err := putObject(s, bucketID, key, fmt.Sprintf("id%d", i), WriteCondition{}); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		prefix, delimiter, startAfter string
		maxKeys                       int
		want                          string // Pages split by |, folders in brackets after the files
	}{
		{"", "/", "", 100, "a.txt z.txt [photos/] [videos/]"},
		{"", "/", "", 1, "a.txt | [photos/] | [videos/] | z.txt"},
		{"", "/", "", 2, "a.txt [photos/] | z.txt [videos/]"},
		{"", "/", "", 4, "a.txt z.txt [photos/] [videos/]"},
		{"photos/", "/", "", 100, "photos/ photos/cat.jpg [photos/2006/]"},
		{"photos/", "/", "", 1, "photos/ | [photos/2006/] | photos/cat.jpg"},
		{"photos", "/", "", 100, "[photos/]"},
		{"photos/", "20", "", 100, "photos/ photos/cat.jpg [photos/20]"},
		{"photos/2006/", "", "", 2, "photos/2006/1 photos/2006/2 | photos/2006/3 photos/2006/4 | photos/2006/5"},
		{"", "/", "photos/2006/3", 100, "z.txt [videos/]"},
	}
	for _, c := range cases {
		var pages []string
		token := ""
		for range len(keys) {
			res, err := s.ListObjectsV2(context.Background(), bucketID, c.prefix, c.delimiter, token, c.startAfter, c.maxKeys)
			if err != nil {
				t.Fatal(err)
			}

			var page []string
			for _, o := range res.Objects {
				page = append(page, o.ObjectKey)
			}
			for _, folder := range res.CommonPrefixes {
				page = append(page, "["+folder+"]")
			}
			pages = append(pages, strings.Join(page, " "))

			token = res.NextContinuationToken
			if !res.IsTruncated {
				break
			}
		}
		if got := strings.Join(pages, " | "); got != c.want {
			t.Errorf("prefix %q, delimiter %q, after %q, max %d: want %s, got %s", c.prefix, c.delimiter, c.startAfter, c.maxKeys, c.want, got)
		}
	}
}

// An upload that finishes while its bucket is being deleted must survive.
func TestDeleteBucketDuringUpload(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()

	upload, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer upload.Rollback(ctx)
	if _, err := replaceObjectTx(ctx, upload, Object{
		ObjectId: "id", BucketId: bucketID, ObjectKey: "k", SizeBytes: 1, ContentType: "text/plain", ETag: "id",
	}, []ObjectSegment{{FileID: "id", Size: 1}}, &WriteCondition{}); err != nil {
		t.Fatal(err)
	}

	deleted := make(chan error, 1)
	go func() { deleted <- s.DeleteBucket(ctx, "bkt", 1, "us-east-1") }()

	waitForLock(t, s)
	if err := upload.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-deleted; !errors.Is(err, ErrBucketNotEmpty) {
		t.Errorf("want ErrBucketNotEmpty, got %v", err)
	}
	if obj, err := s.GetObjectByKey(ctx, bucketID, "k"); err != nil || obj == nil {
		t.Errorf("object is gone: %v, %v", obj, err)
	}

	if _, err := s.DeleteObject(ctx, "id"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBucket(ctx, "bkt", 1, "us-east-1"); err != nil {
		t.Errorf("empty bucket: %v", err)
	}
}

// Deleting by key used to delete a new upload that replaced the checked object just before.
func TestDeleteReplacedObject(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"old", "new"} {
		if err := putObject(s, bucketID, "k", id, WriteCondition{}); err != nil {
			t.Fatal(err)
		}
	}

	if files, err := s.DeleteObject(ctx, "old"); err != nil || len(files) != 0 {
		t.Errorf("replaced object: want no files, got %v, %v", files, err)
	}
	if obj, err := s.GetObjectByKey(ctx, bucketID, "k"); err != nil || obj == nil || obj.ObjectId != "new" {
		t.Fatalf("want the new object to stay, got %v, %v", obj, err)
	}

	if files, err := s.DeleteObject(ctx, "new"); err != nil || !slices.Equal(files, []string{"new"}) {
		t.Errorf("want file new, got %v, %v", files, err)
	}
	if obj, err := s.GetObjectByKey(ctx, bucketID, "k"); err != nil || obj != nil {
		t.Errorf("want no object, got %v, %v", obj, err)
	}
}

func TestConditionalWrites(t *testing.T) {
	s, bucketID := newTestDB(t)
	steps := []struct {
		name, key, id string
		cond          WriteCondition
		want          error
	}{
		{"create", "k", "v1", WriteCondition{IfNoneMatch: "*"}, nil},
		{"create existing", "k", "v2", WriteCondition{IfNoneMatch: "*"}, ErrPreconditionFailed},
		{"wrong etag", "k", "v3", WriteCondition{IfMatch: `"v2"`}, ErrPreconditionFailed},
		{"right etag", "k", "v4", WriteCondition{IfMatch: `"v1"`}, nil},
		{"missing key", "missing", "v5", WriteCondition{IfMatch: `"v1"`}, ErrNoSuchKey},
		// * used to be compared like an etag, so an existing file was never replaced
		{"any etag", "k", "v7", WriteCondition{IfMatch: "*"}, nil},
		{"any etag, missing key", "missing", "v8", WriteCondition{IfMatch: "*"}, ErrNoSuchKey},
		{"no condition", "k", "v6", WriteCondition{}, nil},
	}
	for _, step := range steps {
		if err := putObject(s, bucketID, step.key, step.id, step.cond); !errors.Is(err, step.want) {
			t.Errorf("%s: want %v, got %v", step.name, step.want, err)
		}
	}
}

func TestSetObjectAcl(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	for _, key := range []string{"k", "other"} {
		if err := putObject(s, bucketID, key, key, WriteCondition{}); err != nil {
			t.Fatal(err)
		}
	}

	for _, isPublic := range []bool{true, false} {
		if err := s.SetObjectAcl(ctx, bucketID, "k", isPublic); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]bool{"k": isPublic, "other": false} {
			if obj, err := s.GetObjectByKey(ctx, bucketID, key); err != nil || obj.IsPublic != want {
				t.Errorf("%s: want public %v, got %v, %v", key, want, obj, err)
			}
		}
	}

	if err := s.SetObjectAcl(ctx, bucketID, "missing", true); !errors.Is(err, ErrNoSuchKey) {
		t.Errorf("want ErrNoSuchKey, got %v", err)
	}
}

// Terraform's state lock depends on only one of two simultaneous creates winning.
func TestConditionalCreateRace(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()

	first, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx)
	if _, err := replaceObjectTx(ctx, first, Object{
		ObjectId: "first", BucketId: bucketID, ObjectKey: "lock", SizeBytes: 1, ContentType: "text/plain", ETag: "first",
	}, []ObjectSegment{{FileID: "first", Size: 1}}, &WriteCondition{IfNoneMatch: "*"}); err != nil {
		t.Fatal(err)
	}

	second := make(chan error, 1)
	go func() { second <- putObject(s, bucketID, "lock", "second", WriteCondition{IfNoneMatch: "*"}) }()

	waitForLock(t, s)
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, ErrPreconditionFailed) {
		t.Errorf("want ErrPreconditionFailed, got %v", err)
	}
}

// A failed condition must keep the upload and its parts, so the client can retry.
func TestConditionalMultipartKeepsUpload(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()
	if err := putObject(s, bucketID, "k", "old", WriteCondition{}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "text/plain", "", "", "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveMultipartUploadPart(ctx, "up", 1, "etag", 1, "part"); err != nil {
		t.Fatal(err)
	}

	complete := func(cond WriteCondition) error {
		_, _, err := s.CompleteMultipartUpload(ctx, "up", map[int]string{1: "part"}, Object{
			ObjectId: "new", BucketId: bucketID, ObjectKey: "k", SizeBytes: 1, ContentType: "text/plain", ETag: "new",
		}, []ObjectSegment{{FileID: "part", Size: 1}}, &cond)
		return err
	}
	if err := complete(WriteCondition{IfNoneMatch: "*"}); !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("want ErrPreconditionFailed, got %v", err)
	}
	if err := complete(WriteCondition{IfMatch: `"old"`}); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

// All of these headers are text, so the compiler can't notice if two of them are swapped.
func TestSaveContentHeaders(t *testing.T) {
	s, bucketID := newTestDB(t)
	ctx := context.Background()

	if err := s.CreateMultipartUpload(ctx, "up", "bkt", "k", 1, "type", "disposition", "language", "encoding", "cache", nil, false); err != nil {
		t.Fatal(err)
	}
	mu, err := s.GetMultipartUpload(ctx, "up")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ReplaceObject(ctx, Object{
		ObjectId: "id", BucketId: bucketID, ObjectKey: "k", ETag: "etag", ContentType: *mu.ContentType, ContentDisposition: *mu.ContentDisposition,
		ContentLanguage: *mu.ContentLanguage, ContentEncoding: mu.ContentEncoding, CacheControl: mu.CacheControl,
	}, nil, &WriteCondition{}); err != nil {
		t.Fatal(err)
	}
	obj, err := s.GetObjectByKey(ctx, bucketID, "k")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"type", "disposition", "language", "encoding", "cache"}
	got := []string{obj.ContentType, obj.ContentDisposition, obj.ContentLanguage, obj.ContentEncoding, obj.CacheControl}
	if !slices.Equal(got, want) {
		t.Errorf("want %q, got %q", want, got)
	}
}
