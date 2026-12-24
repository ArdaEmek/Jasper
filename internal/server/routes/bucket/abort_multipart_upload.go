package bucket

import (
	"context"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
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
		utils.S3HandleDBError(w, r, err)
		return
	}

	if mu.BucketName != bucket.Name || mu.ObjectKey != key || mu.UserID != user.Id {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	fs := filesystem.GetInstance()
	if fs == nil {
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	files, err := h.db.DeleteMultipartUpload(context.WithoutCancel(r.Context()), uploadID)
	if err != nil {
		utils.S3HandleDBError(w, r, err)
		return
	}

	// Deleting parts
	if err := fs.DeleteFiles(files); err != nil {
		log.Printf("Failed to delete files of aborted upload %s: %v", uploadID, err)
	}

	w.WriteHeader(http.StatusNoContent)
}
