package bucket

import (
	"cmp"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
	"strings"

	"github.com/segmentio/ksuid"
)

func (h *Handler) createMultipartUploadHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	apiKey, _ := r.Context().Value("apiKey").(*database.ApiKey)

	key := r.PathValue("key")
	if key == "" {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	contentLanguage := r.Header.Get("Content-Language")
	contentDisposition := r.Header.Get("Content-Disposition")
	contentType := cmp.Or(r.Header.Get("Content-Type"), "application/octet-stream")

	metadataSize := len(contentType) + len(contentLanguage) + len(contentDisposition)
	if metadataSize > 2048 {
		utils.S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return
	}

	isPublic := false
	acl := cmp.Or(r.Header.Get("X-Amz-Acl"), r.URL.Query().Get("x-amz-acl"))
	switch acl {
	case "", "private":
	case "public-read":
		isPublic = true
	default:
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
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

	if len(key) > 1024 {
		utils.S3Fail(w, r, "KeyTooLongError", "Your key is too long.")
		return
	}

	uploadID := ksuid.New().String()
	err := h.db.CreateMultipartUpload(
		r.Context(),
		uploadID,
		bucket.Name,
		key,
		apiKey.UserId,
		contentType,
		contentDisposition,
		contentLanguage,
		customMetadata,
		isPublic,
	)
	if err != nil {
		utils.S3HandleDBError(w, r, err)
		return
	}

	utils.S3Response(w, utils.CreateMultipartUploadResponse{
		Bucket:   bucket.Name,
		Key:      key,
		UploadId: uploadID,
	})
}
