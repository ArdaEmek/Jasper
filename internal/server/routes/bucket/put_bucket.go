package bucket

import (
	"errors"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
)

func (h *Handler) putBucketHandler(w http.ResponseWriter, r *http.Request) {
	user, _, err := utils.Authenticate(r, h.db)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	bucketName := r.PathValue("bucket")
	if !utils.IsValidBucketName(bucketName) {
		utils.S3Fail(w, r, "InvalidBucketName", "The specified bucket is not valid.")
		return
	}

	// A file can end up here if a client puts the bucket in the host name
	if r.ContentLength > 0 {
		if err := utils.ReadXMLBody(w, r, &utils.CreateBucketRequest{}); err != nil {
			utils.S3HandleError(w, r, err)
			return
		}
	}

	_, err = h.db.CreateBucket(r.Context(), bucketName, user.Id, "us-east-1")
	if errors.Is(err, database.ErrBucketExists) {
		existingBucket, _ := h.db.GetBucketByName(r.Context(), bucketName) // Only needed for a more exact message
		if existingBucket != nil && existingBucket.OwnerId == user.Id {
			utils.S3Fail(w, r, "BucketAlreadyOwnedByYou", "The bucket that you tried to create already exists, and you own it.")
			return
		}
	}

	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	w.Header().Set("Location", "/"+bucketName)
	w.WriteHeader(http.StatusOK)
}
