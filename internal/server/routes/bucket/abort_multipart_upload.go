package bucket

import (
	"context"
	"errors"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"

	"github.com/jackc/pgx/v5"
)

func (h *Handler) abortMultipartUploadHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	user, _ := r.Context().Value("user").(*database.User)

	key := r.PathValue("key")
	query := r.URL.Query()
	uploadID := query.Get("uploadId")

	if uploadID == "" {
		utils.S3Fail(w, r, "InvalidArgument", "The upload ID query parameter must be specified.")
		return
	}

	// 1. Verify the upload exists and belongs to this bucket/key/user
	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			utils.S3Fail(w, r, "NoSuchUpload", "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.")
			return
		}
		log.Printf("get multipart upload %s: %v", uploadID, err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	if mu.BucketName != bucket.Name || mu.ObjectKey != key || mu.UserID != user.Id {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	files, err := h.db.DeleteMultipartUpload(context.WithoutCancel(r.Context()), uploadID)
	if err != nil {
		log.Printf("delete multipart upload %s: %v", uploadID, err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	// Deleting parts
	fs := filesystem.GetInstance()
	if err := fs.DeleteFiles(files); err != nil {
		log.Printf("cleanup of aborted upload %s: %v", uploadID, err)
	}

	w.WriteHeader(http.StatusNoContent)
}
