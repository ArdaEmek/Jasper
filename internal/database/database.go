package database

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/joho/godotenv/autoload"
)

// Service represents a service that interacts with a database.
type Service interface {
	// Close safely terminates the database pool and cleans up active connections.
	Close()
	// Ping returns an error if the database can't be reached.
	Ping(ctx context.Context) error

	// CreateUser inserts a new user into the database.
	// Returns the created User.
	CreateUser(ctx context.Context, params RegisterParams) (*User, error)
	// GetUser gets the User by their id.
	GetUser(ctx context.Context, id int) (*User, error)
	// GetUserByName gets the User by their username.
	GetUserByName(ctx context.Context, name string) (*User, error)
	// GetUserByEmail gets the User by their email.
	GetUserByEmail(ctx context.Context, email string) (*User, error)

	// GetBucketByName gets the Bucket by its name.
	GetBucketByName(ctx context.Context, name string) (*Bucket, error)
	// CreateBucket inserts a new Bucket into the database.
	// Returns the created Bucket, or ErrBucketExists if the name is taken.
	CreateBucket(ctx context.Context, name string, ownerId int, region string) (*Bucket, error)
	DeleteBucket(ctx context.Context, name string, ownerId int, region string) error
	ListBucketsByOwnerId(ctx context.Context, ownerId int) ([]Bucket, error)
	IsBucketEmpty(ctx context.Context, bucketId int, bucketName string) (bool, error)

	GetObjectByKey(ctx context.Context, bucketId int, objectKey string) (*Object, error)
	GetObject(ctx context.Context, objectId string) (*Object, error)
	ListObjectsV2(ctx context.Context, bucketId int, prefix, delimiter, continuationToken, startAfter string, maxKeys int) (*ListObjectsV2Result, error)
	DeleteObject(ctx context.Context, objectID string) ([]string, error)
	SetObjectAcl(ctx context.Context, bucketID int, objectKey string, isPublic bool) error

	GetObjectSegments(ctx context.Context, objectID string) ([]ObjectSegment, error)
	ReplaceObject(ctx context.Context, o Object, segs []ObjectSegment, cond *WriteCondition) ([]string, error)
	CompleteMultipartUpload(ctx context.Context, uploadID string, used map[int]string,
		o Object, segs []ObjectSegment, cond *WriteCondition) (oldFiles, unused []string, err error)

	CreateMultipartUpload(ctx context.Context, uploadID, bucketName, objectKey string, userID int, contentType, contentDisp, contentLang, contentEncoding, cacheControl string, customMeta map[string]string, isPublic bool) error
	GetMultipartUpload(ctx context.Context, uploadID string) (*MultipartUpload, error)
	SaveMultipartUploadPart(ctx context.Context, uploadID string, partNumber int, etag string, size int64, fileID string) (*string, error)
	ListMultipartUploadParts(ctx context.Context, uploadID string, partNumberMarker int, maxParts int) ([]MultipartUploadPart, error)
	DeleteMultipartUpload(ctx context.Context, uploadID string) ([]string, error)
	ListExpiredUploads(ctx context.Context) ([]string, error)

	// ValidatePresignedUrl verifies an S3-compatible presigned URL's expiration and constraints.
	// Returns the authenticated User and their ApiKey, or an AuthError if validation fails.
	ValidatePresignedUrl(ctx context.Context, r *http.Request) (*User, *ApiKey, *AuthError)
	// ValidateHeaderAuth verifies S3-compatible authentication credentials provided in the HTTP request headers.
	// Returns the authenticated User and their ApiKey, or an AuthError if validation fails.
	ValidateHeaderAuth(ctx context.Context, r *http.Request) (*User, *ApiKey, *AuthError)

	// CreateApiKey creates a new API key for the given user ID.
	CreateApiKey(ctx context.Context, userId int, permissionLevel string) (*ApiKey, error)
	// GetApiKeysByUserId gets all API keys for the given user ID.
	GetApiKeysByUserId(ctx context.Context, userId int) ([]ApiKey, error)
}

type service struct {
	db *pgxpool.Pool
}

var (
	database   = os.Getenv("DB_DATABASE")
	password   = os.Getenv("DB_PASSWORD")
	username   = os.Getenv("DB_USERNAME")
	port       = os.Getenv("DB_PORT")
	host       = os.Getenv("DB_HOST")
	schema     = os.Getenv("DB_SCHEMA")
	dbInstance *service
	once       sync.Once
)

func New() Service {
	once.Do(func() {
		log.Println("Initializing database...")
		connStr := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?search_path=%s", username, password, host, port, database, schema)
		db, err := pgxpool.New(context.Background(), connStr)
		if err != nil {
			log.Fatal(err)
		}

		dbInstance = &service{
			db: db,
		}

		log.Println("Database initialized.")
	})

	return dbInstance
}

func (s *service) Ping(ctx context.Context) error {
	return s.db.Ping(ctx)
}

// Close closes the database connection.
// It logs a message indicating the disconnection from the specific database.
// If the connection is successfully closed, it returns nil.
// If an error occurs while closing the connection, it returns the error.
func (s *service) Close() {
	log.Printf("Disconnected from database: %s", database)
	s.db.Close()
}

// IsInvalidText is true if the text contains broken UTF-8 or a zero byte
func IsInvalidText(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "22021" || pgErr.Code == "22P05") // 22P05 is the same for JSON
}

// IsEtagMatching checks an If-Match or If-None-Match header, which can be a list or * for any file
func IsEtagMatching(header, etag string) bool {
	for v := range strings.SplitSeq(header, ",") {
		v = strings.TrimPrefix(strings.TrimSpace(v), "W/")
		if v == "*" || strings.Trim(v, `"`) == etag {
			return true
		}
	}

	return false
}
