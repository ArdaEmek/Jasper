package bucket

import (
	"cmp"
	"context"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
	"slices"
	"strconv"
	"strings"
)

var unsupportedSubresources = []string{
	"accelerate", "analytics", "attributes", "cors", "encryption", "intelligent-tiering",
	"inventory", "legal-hold", "lifecycle", "logging", "metadataConfiguration", "metadataTable", "metrics", "notification",
	"object-lock", "ownershipControls", "policy", "policyStatus", "publicAccessBlock", "renameObject", "replication",
	"requestPayment", "retention", "tagging", "uploads", "versionId", "versioning", "versions", "website",
}

// unsupportedHeaders are the beginnings of header names, so "x-amz-grant-" also covers "x-amz-grant-read"
var unsupportedHeaders = []string{
	"x-amz-bucket-object-lock-enabled", "x-amz-copy-source", "x-amz-grant-", "x-amz-if-match-last-modified-time",
	"x-amz-object-lock-", "x-amz-server-side-encryption", "x-amz-tagging", "x-amz-website-redirect-location",
	"x-amz-write-offset-bytes",
}

type Handler struct {
	db database.Service
}

func New() *Handler {
	db := database.New()
	return &Handler{db: db}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	r.SetPathValue("bucket", bucket)
	r.SetPathValue("key", key)

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if bucket == "" && key == "" {
			h.listBucketsHandler(w, r)
			return
		}

		h.getRouter(w, r)
	case http.MethodPut:
		h.putRouter(w, r)
	case http.MethodPost:
		h.postRouter(w, r)
	case http.MethodDelete:
		h.deleteRouter(w, r)
	default:
		w.Header().Set("Allow", "DELETE, GET, HEAD, POST, PUT")
		utils.S3Fail(w, r, "MethodNotAllowed", "The specified method is not allowed against this resource.")
	}
}

func (h *Handler) postRouter(w http.ResponseWriter, r *http.Request) {
	if hasUnsupportedHeader(r) {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	if r.URL.Query().Has("uploads") {
		h.middleware(h.createMultipartUploadHandler)(w, r)
		return
	}

	if r.URL.Query().Has("uploadId") {
		h.middleware(h.completeMultipartUploadHandler)(w, r)
		return
	}

	if r.URL.Query().Has("delete") {
		h.middleware(h.delObjectsHandler)(w, r)
		return
	}

	utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
}

func (h *Handler) getRouter(w http.ResponseWriter, r *http.Request) {
	if !isFeatureSupported(r) {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	key := r.PathValue("key")

	// Checks if request is HeadBucket, ListObjects or GetBucketLocation
	if key == "" {
		if r.Method == http.MethodHead {
			// The middleware checks the login and the bucket, there is nothing more to do
			h.middleware(func(http.ResponseWriter, *http.Request) {})(w, r)
			return
		}

		if r.URL.Query().Has("location") {
			h.middleware(h.getBucketLocationHandler)(w, r)
			return
		}

		h.middleware(h.listObjectsHandler)(w, r)

		return
	}

	// Checks if request is GetObjectAcl
	if isObjectAcl(r) {
		h.middleware(h.getObjectAclHandler)(w, r)
		return
	}

	// Checks if request is ListParts
	if r.URL.Query().Has("uploadId") {
		h.middleware(h.listPartsHandler)(w, r)
		return
	}

	h.getObjectMiddleware(h.getObjectHandler)(w, r)
}

func (h *Handler) putRouter(w http.ResponseWriter, r *http.Request) {
	if !isFeatureSupported(r) {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	key := r.PathValue("key")

	// Checks if request is PutBucket
	if key == "" {
		h.putBucketHandler(w, r)
		return
	}

	// Checks if request is PutObjectAcl
	if isObjectAcl(r) {
		h.middleware(h.putObjectAclHandler)(w, r)
		return
	}

	// Checks if request is UploadPart. One of them is enough, or a part with a forgotten one would replace the whole file.
	if r.URL.Query().Has("partNumber") || r.URL.Query().Has("uploadId") {
		h.middleware(h.uploadPartHandler)(w, r)
		return
	}

	h.middleware(h.putObjectHandler)(w, r)
}

func (h *Handler) deleteRouter(w http.ResponseWriter, r *http.Request) {
	if !isFeatureSupported(r) {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	key := r.PathValue("key")

	// Checks if request is DeleteBucket
	if key == "" {
		h.deleteBucketHandler(w, r)
		return
	}

	// Checks if request is AbortMultipartUpload
	if r.URL.Query().Has("uploadId") {
		h.middleware(h.abortMultipartUploadHandler)(w, r)
		return
	}

	h.middleware(h.delObjectHandler)(w, r)
}

func (h *Handler) middleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, apiKey, err := utils.Authenticate(r, h.db)
		if err != nil {
			utils.S3HandleError(w, r, err)
			return
		}

		// Get Bucket
		bucket, err := h.db.GetBucketByName(r.Context(), r.PathValue("bucket"))
		if err != nil {
			utils.S3HandleError(w, r, err)
			return
		}

		if bucket == nil {
			utils.S3Fail(w, r, "NoSuchBucket", "The specified bucket does not exist.")
			return
		}

		if bucket.OwnerId != user.Id || !isExpectedOwner(r, bucket) {
			utils.S3Fail(w, r, "AccessDenied", "Access Denied")
			return
		}

		ctx := context.WithValue(r.Context(), "bucket", bucket)
		ctx = context.WithValue(ctx, "user", user)
		ctx = context.WithValue(ctx, "apiKey", apiKey)
		r = r.WithContext(ctx)

		next(w, r)
	}
}

func (h *Handler) getObjectMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var user *database.User
		var apiKey *database.ApiKey

		// Public files can be read without a login
		query := r.URL.Query()
		isAnonymous := r.Header.Get("Authorization") == "" && query.Get("X-Amz-Signature") == "" && !query.Has("X-Amz-Credential")
		if !isAnonymous {
			var err error
			user, apiKey, err = utils.Authenticate(r, h.db)
			if err != nil {
				utils.S3HandleError(w, r, err)
				return
			}
		}

		// Get Bucket
		bucket, err := h.db.GetBucketByName(r.Context(), r.PathValue("bucket"))
		if err != nil {
			utils.S3HandleError(w, r, err)
			return
		}

		if bucket == nil {
			utils.S3Fail(w, r, "NoSuchBucket", "The specified bucket does not exist.")
			return
		}

		if !isExpectedOwner(r, bucket) {
			utils.S3Fail(w, r, "AccessDenied", "Access Denied")
			return
		}

		if user != nil && bucket.OwnerId != user.Id {
			user, apiKey = nil, nil
		}

		ctx := context.WithValue(r.Context(), "bucket", bucket)
		ctx = context.WithValue(ctx, "user", user)
		ctx = context.WithValue(ctx, "apiKey", apiKey)
		r = r.WithContext(ctx)

		next(w, r)
	}
}

func isFeatureSupported(r *http.Request) bool {
	query := r.URL.Query()
	if query.Has("acl") && !isObjectAcl(r) {
		return false
	}

	return !hasUnsupportedHeader(r) && !slices.ContainsFunc(unsupportedSubresources, query.Has)
}

func isObjectAcl(r *http.Request) bool {
	isGetOrPut := r.Method == http.MethodGet || r.Method == http.MethodPut
	return isGetOrPut && r.URL.Query().Has("acl") && r.PathValue("key") != ""
}

// hasUnsupportedHeader also checks the query, because some SDKs put these headers in presigned links
func hasUnsupportedHeader(r *http.Request) bool {
	for _, values := range []map[string][]string{r.Header, r.URL.Query()} {
		for name := range values {
			isPrefix := func(prefix string) bool { return strings.HasPrefix(strings.ToLower(name), prefix) }
			if slices.ContainsFunc(unsupportedHeaders, isPrefix) {
				return true
			}
		}
	}

	return false
}

// isExpectedOwner is false if the client expects the bucket to belong to someone else
func isExpectedOwner(r *http.Request, bucket *database.Bucket) bool {
	expected := cmp.Or(r.Header.Get("X-Amz-Expected-Bucket-Owner"), r.URL.Query().Get("x-amz-expected-bucket-owner"))
	return expected == "" || expected == strconv.Itoa(bucket.OwnerId)
}
