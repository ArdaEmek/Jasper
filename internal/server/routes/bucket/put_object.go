package bucket

import (
	"context"
	"errors"
	"fmt"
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
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	metadataSize := len(contentType) + len(contentLanguage) + len(contentDisposition)
	if metadataSize > 2048 {
		utils.S3Fail(w, r, "MetadataTooLarge", "Your system metadata exceeds the maximum allowed size (2 KB)")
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
		utils.S3Fail(w, r, "MetadataTooLarge", "Your user metadata exceeds the maximum allowed size (2 KB)")
		return
	}

	isPublic := false
	acl := r.Header.Get("X-Amz-Acl")
	if acl == "" {
		acl = query.Get("x-amz-acl")
	}

	switch acl {
	case "", "private":
	case "public-read":
		isPublic = true
	default:
		utils.S3Fail(w, r, "NotImplemented", "Only the private and public-read ACLs are supported")
		return
	}

	cond := database.WriteCondition{IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match")}
	if cond.IfNoneMatch != "" && cond.IfNoneMatch != "*" {
		utils.S3Fail(w, r, "NotImplemented", "Only If-None-Match: * is supported")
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

		switch {
		case errors.Is(err, database.ErrPreconditionFailed):
			utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions you specified did not hold.")
		case errors.Is(err, database.ErrNoSuchKey):
			utils.S3Fail(w, r, "NoSuchKey", "The specified key does not exist.")
		default:
			log.Printf("Database error creating object: %v\n", err)
			utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		}
		return
	}

	if err := fs.DeleteFiles(oldFiles); err != nil {
		log.Printf("cleanup after overwrite: %v", err)
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", saved.ETag))
	w.Header().Set("X-Amz-Checksum-Crc32", saved.CRC32)
	w.WriteHeader(http.StatusOK)
}
