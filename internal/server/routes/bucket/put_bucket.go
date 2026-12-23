package bucket

import (
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
)

func (h *Handler) putBucketHandler(w http.ResponseWriter, r *http.Request) {

	// Check auth header
	authHeader := r.Header.Get("Authorization")
	querySignature := r.URL.Query().Get("X-Amz-Signature")
	if authHeader == "" && querySignature == "" {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	// Validate token
	var user *database.User
	var authErr *database.AuthError

	if len(authHeader) > 0 {
		user, _, authErr = h.db.ValidateHeaderAuth(r.Context(), r)
	} else {
		user, _, authErr = h.db.ValidatePresignedUrl(r.Context(), r)
	}

	if authErr != nil {
		utils.S3Fail(w, r, authErr.Code, authErr.Message)
		return
	}

	if user == nil {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	bucketName := r.PathValue("bucket")
	if len(bucketName) < 3 || len(bucketName) > 63 {
		utils.S3Fail(w, r, "InvalidBucketName", "The specified bucket is not valid.")
		return
	}

	existingBucket, err := h.db.GetBucketByName(r.Context(), bucketName)
	if err != nil {
		log.Printf("Database error checking bucket existence: %v", err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	if existingBucket != nil {
		if existingBucket.OwnerId == user.Id {
			utils.S3Fail(w, r, "BucketAlreadyOwnedByYou", "Your previous request to create the named bucket succeeded and you already own it.")
		} else {
			utils.S3Fail(w, r, "BucketAlreadyExists", "The requested bucket name is not available. The bucket namespace is shared by all users of the system. Specify a different name and try again.")
		}
		return
	}

	_, err = h.db.CreateBucket(r.Context(), bucketName, user.Id, "us-east-1")
	if err != nil {
		log.Printf("Database error creating bucket: %v", err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	w.Header().Set("Location", "/"+bucketName)
	w.WriteHeader(http.StatusOK)
}
