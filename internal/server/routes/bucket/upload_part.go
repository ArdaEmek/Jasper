package bucket

import (
	"context"
	"net/http"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) uploadPartHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	uploadID := query.Get("uploadId")
	partNumberStr := query.Get("partNumber")

	partNumber, err := strconv.Atoi(partNumberStr)
	if err != nil || partNumber < 1 || partNumber > 10000 {
		utils.S3Fail(w, r, "InvalidArgument", "Part number must be an integer between 1 and 10000, inclusive")
		return
	}

	if _, err := utils.GetOwnUpload(r, h.db); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	fs := filesystem.GetInstance()

	saved, err := utils.SaveBody(w, r, fs)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	oldFileID, err := h.db.SaveMultipartUploadPart(context.WithoutCancel(r.Context()), uploadID, partNumber, saved.ETag, saved.Size, saved.FileID)
	if err != nil {
		_ = fs.DeleteFile(saved.FileID)
		utils.S3HandleError(w, r, err)
		return
	}

	if oldFileID != nil {
		_ = fs.DeleteFile(*oldFileID)
	}

	w.Header().Set("ETag", `"`+saved.ETag+`"`)
	w.Header().Set("X-Amz-Checksum-Crc32", saved.CRC32)
	w.WriteHeader(http.StatusOK)
}
