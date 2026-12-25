package bucket

import (
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"

	"github.com/segmentio/ksuid"
)

func (h *Handler) createMultipartUploadHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	apiKey, _ := r.Context().Value("apiKey").(*database.ApiKey)

	if r.PathValue("key") == "" {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	obj, err := utils.ReadObjectData(r)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	uploadID := ksuid.New().String()
	err = h.db.CreateMultipartUpload(
		r.Context(),
		uploadID,
		bucket.Name,
		obj.ObjectKey,
		apiKey.UserId,
		obj.ContentType,
		obj.ContentDisposition,
		obj.ContentLanguage,
		obj.ContentEncoding,
		obj.CacheControl,
		obj.CustomMetadata,
		obj.IsPublic,
	)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	utils.S3Response(w, utils.CreateMultipartUploadResponse{
		Bucket:   bucket.Name,
		Key:      obj.ObjectKey,
		UploadId: uploadID,
	})
}
