package database

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Object struct {
	ObjectId           string
	BucketId           int
	ObjectKey          string
	SizeBytes          int64
	ContentType        string
	ContentDisposition string
	ContentLanguage    string
	ContentEncoding    string
	CacheControl       string
	CustomMetadata     map[string]string
	ETag               string
	CreatedAt          time.Time
	IsPublic           bool
}

type ListObjectsV2Result struct {
	Objects               []Object
	CommonPrefixes        []string
	NextContinuationToken string
	IsTruncated           bool
}

func (s *service) GetObject(ctx context.Context, objectId string) (*Object, error) {
	var obj Object
	var customMetaBytes []byte

	query := `
		SELECT object_id, bucket_id, object_key, size_bytes, content_type, etag, content_disposition, content_language, content_encoding, cache_control, custom_metadata, created_at, is_public
		FROM objects
		WHERE object_id = $1
	`

	err := s.db.QueryRow(ctx, query, objectId).Scan(
		&obj.ObjectId,
		&obj.BucketId,
		&obj.ObjectKey,
		&obj.SizeBytes,
		&obj.ContentType,
		&obj.ETag,
		&obj.ContentDisposition,
		&obj.ContentLanguage,
		&obj.ContentEncoding,
		&obj.CacheControl,
		&customMetaBytes,
		&obj.CreatedAt,
		&obj.IsPublic,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	if len(customMetaBytes) > 0 {
		_ = json.Unmarshal(customMetaBytes, &obj.CustomMetadata)
	}

	return &obj, nil
}

func (s *service) GetObjectByKey(ctx context.Context, bucketId int, objectKey string) (*Object, error) {
	var obj Object
	var customMetaBytes []byte

	query := `
		SELECT object_id, bucket_id, object_key, size_bytes, content_type, etag, content_disposition, content_language, content_encoding, cache_control, custom_metadata, created_at, is_public
		FROM objects
		WHERE bucket_id = $1 AND object_key = $2
	`

	err := s.db.QueryRow(ctx, query, bucketId, objectKey).Scan(
		&obj.ObjectId,
		&obj.BucketId,
		&obj.ObjectKey,
		&obj.SizeBytes,
		&obj.ContentType,
		&obj.ETag,
		&obj.ContentDisposition,
		&obj.ContentLanguage,
		&obj.ContentEncoding,
		&obj.CacheControl,
		&customMetaBytes,
		&obj.CreatedAt,
		&obj.IsPublic,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	if len(customMetaBytes) > 0 {
		_ = json.Unmarshal(customMetaBytes, &obj.CustomMetadata)
	}

	return &obj, nil
}

// lastChar comes after every other character, so folder + lastChar jumps behind a folder
const lastChar = "\U0010FFFF"

// folderOf returns the key up to the first delimiter after the prefix, or "" if it isn't in a folder
func folderOf(key, prefix, delimiter string) string {
	rest, hasPrefix := strings.CutPrefix(key, prefix)
	name, _, hasDelimiter := strings.Cut(rest, delimiter)
	if delimiter == "" || !hasPrefix || !hasDelimiter {
		return ""
	}

	return prefix + name + delimiter
}

// ListObjectsV2 lists objects by key and groups them into folders if there is a delimiter.
// The query repeats itself: each round finds the next key and jumps behind its folder, so big folders aren't read.
func (s *service) ListObjectsV2(ctx context.Context, bucketId int, prefix, delimiter, continuationToken, startAfter string, maxKeys int) (*ListObjectsV2Result, error) {
	res := &ListObjectsV2Result{}
	if maxKeys == 0 {
		return res, nil
	}

	query := `
		WITH RECURSIVE entries AS (
			-- Round 0 is only the starting point
			SELECT 0 AS n, NULL::objects AS object, $3::text COLLATE "C" AS object_key, $4::text COLLATE "C" AS folder
			UNION ALL
			SELECT e.n + 1, next.*
			FROM entries e CROSS JOIN LATERAL (
				SELECT o, o.object_key,
				       CASE WHEN $5 <> '' AND strpos(substr(o.object_key, length($2) + 1), $5) > 0
				            THEN left(o.object_key, length($2) + strpos(substr(o.object_key, length($2) + 1), $5) + length($5) - 1)
				            ELSE '' END
				FROM objects o
				WHERE o.bucket_id = $1
				  AND o.object_key >= $2
				  AND o.object_key > CASE WHEN e.folder = '' THEN e.object_key ELSE e.folder || $6 END
				  AND (e.folder = '' OR NOT starts_with(o.object_key, e.folder))
				ORDER BY o.object_key
				LIMIT 1
			) next
			-- The prefix is checked here, so the search stops at the first key without it
			WHERE e.n < $7 AND starts_with(next.object_key, $2)
		)
		SELECT folder, (object).object_id, (object).bucket_id, (object).object_key, (object).size_bytes,
		       (object).content_type, (object).etag, (object).content_disposition, (object).content_language,
		       (object).created_at, (object).is_public
		FROM entries
		WHERE n > 0
		ORDER BY n
	`

	last := cmp.Or(continuationToken, startAfter) // Last key or folder in the list

	// One more than needed shows if the list goes on
	rows, err := s.db.Query(ctx, query, bucketId, prefix, last, folderOf(last, prefix, delimiter), delimiter, lastChar, maxKeys+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var folder string
		var obj Object
		err := rows.Scan(
			&folder,
			&obj.ObjectId,
			&obj.BucketId,
			&obj.ObjectKey,
			&obj.SizeBytes,
			&obj.ContentType,
			&obj.ETag,
			&obj.ContentDisposition,
			&obj.ContentLanguage,
			&obj.CreatedAt,
			&obj.IsPublic,
		)
		if err != nil {
			return nil, err
		}

		if len(res.Objects)+len(res.CommonPrefixes) == maxKeys {
			res.IsTruncated = true
			res.NextContinuationToken = last
			return res, nil
		}

		last = cmp.Or(folder, obj.ObjectKey)
		if folder != "" {
			res.CommonPrefixes = append(res.CommonPrefixes, folder)
			continue
		}

		res.Objects = append(res.Objects, obj)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return res, nil
}

// DeleteObject deletes by ID, because the key could've been replaced already
func (s *service) DeleteObject(ctx context.Context, objectID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		WITH files AS (
			SELECT file_id FROM object_segments WHERE object_id = $1
		), del AS (
			DELETE FROM objects WHERE object_id = $1
		)
		SELECT file_id FROM files`, objectID)

	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *service) SetObjectAcl(ctx context.Context, bucketID int, objectKey string, isPublic bool) error {
	res, err := s.db.Exec(ctx, `UPDATE objects SET is_public = $1 WHERE bucket_id = $2 AND object_key = $3`, isPublic, bucketID, objectKey)
	if err != nil {
		return err
	}

	if res.RowsAffected() == 0 {
		return ErrNoSuchKey
	}

	return nil
}
