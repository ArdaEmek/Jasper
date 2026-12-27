package bucket

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
	"strings"
)

func (h *Handler) delObjectHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	apiKey, _ := r.Context().Value("apiKey").(*database.ApiKey)

	if apiKey.PermissionLevel == "read_only" {
		utils.S3Fail(w, r, "AccessDenied", "The provided API key has read-only permissions and cannot modify resources.")
		return
	}

	expectedOwner := cmp.Or(r.Header.Get("X-Amz-Expected-Bucket-Owner"), r.URL.Query().Get("x-amz-expected-bucket-owner"))
	if expectedOwner != "" && expectedOwner != strconv.Itoa(bucket.OwnerId) {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	reqETag := cmp.Or(r.Header.Get("If-Match"), r.URL.Query().Get("if-match"))
	reqSize := cmp.Or(r.Header.Get("X-Amz-If-Match-Size"), r.URL.Query().Get("x-amz-if-match-size"))

	key := r.PathValue("key")
	if key == "" {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	existingObj, err := h.db.GetObjectByKey(r.Context(), bucket.Id, key)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if existingObj == nil {
		if reqETag != "" || reqSize != "" {
			utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
			return
		}

		w.WriteHeader(http.StatusNoContent)
		return
	}

	if reqETag != "" {
		reqETag := strings.Trim(reqETag, `"`)
		dbETag := strings.Trim(existingObj.ETag, `"`)

		if reqETag != dbETag {
			utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
			return
		}
	}

	if reqSize != "" {
		expectedSize, err := strconv.ParseInt(reqSize, 10, 64)
		if err != nil || expectedSize != existingObj.SizeBytes {
			utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
			return
		}
	}

	fs := filesystem.GetInstance()
	if fs == nil {
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	files, err := h.db.DeleteObject(context.WithoutCancel(r.Context()), existingObj.ObjectId)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if err := fs.DeleteFiles(files); err != nil {
		log.Printf("Failed to physically delete file %s: %v", existingObj.ObjectId, err)
	}

	w.WriteHeader(http.StatusNoContent)
}
