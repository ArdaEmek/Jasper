package bucket

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strings"
)

func (h *Handler) putObjectHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	key := r.PathValue("key")
	contentLanguage := r.Header.Get("Content-Language")
	contentDisposition := r.Header.Get("Content-Disposition")
	contentType := cmp.Or(r.Header.Get("Content-Type"), "application/octet-stream")

	metadataSize := len(contentType) + len(contentLanguage) + len(contentDisposition)
	if metadataSize > 2048 {
		utils.S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return
	}

	customMetadata := make(map[string]string)
	customMetadataSize := 0
	const metaPrefix = "X-Amz-Meta-"
	for key, val := range r.Header {
		if strings.HasPrefix(key, metaPrefix) && len(val) > 0 {
			k := strings.ToLower(key[len(metaPrefix):])
			customMetadata[k] = val[0]
			customMetadataSize += len(k) + len(val[0])
		}
	}

	if customMetadataSize > 2048 {
		utils.S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return
	}

	isPublic := false
	acl := cmp.Or(r.Header.Get("X-Amz-Acl"), query.Get("x-amz-acl"))
	switch acl {
	case "", "private":
	case "public-read":
		isPublic = true
	default:
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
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

	oldFiles, err := h.db.ReplaceObject(context.WithoutCancel(r.Context()), database.Object{
		ObjectId:           saved.FileID,
		BucketId:           bucket.Id,
		ObjectKey:          key,
		SizeBytes:          saved.Size,
		ContentType:        contentType,
		ContentDisposition: contentDisposition,
		ContentLanguage:    contentLanguage,
		CustomMetadata:     customMetadata,
		ETag:               saved.ETag,
		IsPublic:           isPublic,
	}, []database.ObjectSegment{{FileID: saved.FileID, Size: saved.Size, Start: 0}}, &cond)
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
