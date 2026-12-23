package bucket

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) uploadPartHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	user, _ := r.Context().Value("user").(*database.User)

	key := r.PathValue("key")
	query := r.URL.Query()
	uploadID := query.Get("uploadId")
	partNumberStr := query.Get("partNumber")

	partNumber, err := strconv.Atoi(partNumberStr)
	if err != nil || partNumber < 1 || partNumber > 10000 {
		utils.S3Fail(w, r, "InvalidArgument", "Part number must be an integer between 1 and 10000, inclusive")
		return
	}

	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		utils.S3Fail(w, r, "NoSuchUpload", "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.")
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

	saved := utils.SaveBody(w, r, fs)
	if saved == nil {
		return
	}

	oldFileID, err := h.db.SaveMultipartUploadPart(context.WithoutCancel(r.Context()), uploadID, partNumber, saved.ETag, saved.Size, saved.FileID)
	if err != nil {
		_ = fs.DeleteFile(saved.FileID)
		log.Printf("Database error saving part metadata: %v\n", err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	if oldFileID != nil {
		_ = fs.DeleteFile(*oldFileID)
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", saved.ETag))
	w.Header().Set("X-Amz-Checksum-Crc32", saved.CRC32)
	w.WriteHeader(http.StatusOK)
}
