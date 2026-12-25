package bucket

import (
	"context"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
)

func (h *Handler) putObjectHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	obj := utils.ReadObjectData(w, r)
	if obj == nil {
		return
	}

	cond := database.WriteCondition{IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match")}
	if cond.IfNoneMatch != "" && cond.IfNoneMatch != "*" {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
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

	obj.ObjectId = saved.FileID
	obj.BucketId = bucket.Id
	obj.SizeBytes = saved.Size
	obj.ETag = saved.ETag

	oldFiles, err := h.db.ReplaceObject(context.WithoutCancel(r.Context()), *obj, []database.ObjectSegment{{FileID: saved.FileID, Size: saved.Size, Start: 0}}, &cond)
	if err != nil {
		_ = fs.DeleteFile(saved.FileID)
		utils.S3HandleDBError(w, r, err)
		return
	}

	if err := fs.DeleteFiles(oldFiles); err != nil {
		log.Printf("Failed to delete replaced files: %v", err)
	}

	w.Header().Set("ETag", `"`+saved.ETag+`"`)
	w.Header().Set("X-Amz-Checksum-Crc32", saved.CRC32)
	w.WriteHeader(http.StatusOK)
}
