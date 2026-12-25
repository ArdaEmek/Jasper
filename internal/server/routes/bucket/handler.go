package bucket

import (
	"context"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
	"slices"
)

var unsupportedSubresources = []string{
	"accelerate", "acl", "analytics", "attributes", "cors", "encryption", "intelligent-tiering",
	"inventory", "legal-hold", "lifecycle", "logging", "metrics", "notification",
	"object-lock", "ownershipControls", "policy", "policyStatus", "publicAccessBlock", "replication",
	"requestPayment", "retention", "tagging", "uploads", "versioning", "versions", "website", "x-amz-copy-source",
}

type Handler struct {
	db database.Service
}

func New() *Handler {
	db := database.New()
	return &Handler{db: db}
}

func (h *Handler) RegisterEndpoints(mux *http.ServeMux) {
	mux.HandleFunc("GET /", h.listBucketsHandler)

	mux.HandleFunc("GET /{bucket}", h.getRouter)
	mux.HandleFunc("GET /{bucket}/{key...}", h.getRouter)

	mux.HandleFunc("PUT /{bucket}", h.putRouter)
	mux.HandleFunc("PUT /{bucket}/{key...}", h.putRouter)

	mux.HandleFunc("POST /{bucket}", h.postRouter)
	mux.HandleFunc("POST /{bucket}/{key...}", h.postRouter)

	mux.HandleFunc("DELETE /{bucket}", h.deleteRouter)
	mux.HandleFunc("DELETE /{bucket}/{key...}", h.deleteRouter)
}

func (h *Handler) postRouter(w http.ResponseWriter, r *http.Request) {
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

	// Checks if request is ListObjects or GetBucketLocation
	if key == "" || key == "/" {
		if r.URL.Query().Has("location") {
			h.middleware(h.getBucketLocationHandler)(w, r)
			return
		}

		h.middleware(h.listObjectsHandler)(w, r)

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
	if key == "" || key == "/" {
		h.putBucketHandler(w, r)
		return
	}

	// Checks if request is UploadPart
	if r.URL.Query().Has("partNumber") && r.URL.Query().Has("uploadId") {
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
	if key == "" || key == "/" {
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

		// Check auth header
		authHeader := r.Header.Get("Authorization")
		querySignature := r.URL.Query().Get("X-Amz-Signature")
		if authHeader == "" && querySignature == "" {
			utils.S3Fail(w, r, "AccessDenied", "Access Denied")
			return
		}

		// Validate token
		var user *database.User
		var apiKey *database.ApiKey
		var authErr *database.AuthError

		if len(authHeader) > 0 {
			user, apiKey, authErr = h.db.ValidateHeaderAuth(r.Context(), r)
		} else {
			user, apiKey, authErr = h.db.ValidatePresignedUrl(r.Context(), r)
		}

		if authErr != nil {
			utils.S3Fail(w, r, authErr.Code, authErr.Message)
			return
		}

		if user == nil || apiKey == nil {
			utils.S3Fail(w, r, "AccessDenied", "Access Denied")
			return
		}

		// Get Bucket
		bucketName := r.PathValue("bucket")
		if len(bucketName) < 3 || len(bucketName) > 63 {
			utils.S3Fail(w, r, "InvalidBucketName", "The specified bucket is not valid.")
			return
		}

		bucket, err := h.db.GetBucketByName(r.Context(), bucketName)
		if err != nil {
			utils.S3HandleDBError(w, r, err)
			return
		}

		if bucket == nil {
			utils.S3Fail(w, r, "NoSuchBucket", "The specified bucket does not exist.")
			return
		}

		if bucket.OwnerId != user.Id {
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

		authHeader := r.Header.Get("Authorization")
		querySignature := r.URL.Query().Get("X-Amz-Signature")

		if authHeader == "" && querySignature == "" {
			if r.URL.Query().Has("X-Amz-Credential") {
				utils.S3Fail(w, r, "AccessDenied", "Access Denied")
				return
			}
		} else {
			var authErr *database.AuthError
			if len(authHeader) > 0 {
				user, apiKey, authErr = h.db.ValidateHeaderAuth(r.Context(), r)
			} else {
				user, apiKey, authErr = h.db.ValidatePresignedUrl(r.Context(), r)
			}

			if authErr != nil {
				utils.S3Fail(w, r, authErr.Code, authErr.Message)
				return
			}

			if user == nil || apiKey == nil {
				utils.S3Fail(w, r, "AccessDenied", "Access Denied")
				return
			}
		}

		// Get Bucket
		bucketName := r.PathValue("bucket")
		if len(bucketName) < 3 || len(bucketName) > 63 {
			utils.S3Fail(w, r, "InvalidBucketName", "The specified bucket is not valid.")
			return
		}

		bucket, err := h.db.GetBucketByName(r.Context(), bucketName)
		if err != nil {
			utils.S3HandleDBError(w, r, err)
			return
		}

		if bucket == nil {
			utils.S3Fail(w, r, "NoSuchBucket", "The specified bucket does not exist.")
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
	return r.Header.Get("X-Amz-Copy-Source") == "" &&
		!slices.ContainsFunc(unsupportedSubresources, r.URL.Query().Has)
}
