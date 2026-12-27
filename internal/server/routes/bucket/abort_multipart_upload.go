package bucket

import (
	"context"
	"log"
	"net/http"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
)

func (h *Handler) abortMultipartUploadHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	uploadID := query.Get("uploadId")

	if uploadID == "" {
		utils.S3Fail(w, r, "InvalidArgument", "The upload ID query parameter must be specified.")
		return
	}

	// 1. Verify the upload exists and belongs to this bucket/key/user
	if _, err := utils.GetOwnUpload(r, h.db); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	fs := filesystem.GetInstance()

	files, err := h.db.DeleteMultipartUpload(context.WithoutCancel(r.Context()), uploadID)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	// Deleting parts
	if err := fs.DeleteFiles(files); err != nil {
		log.Printf("Failed to delete files of aborted upload %s: %v", uploadID, err)
	}

	w.WriteHeader(http.StatusNoContent)
}
