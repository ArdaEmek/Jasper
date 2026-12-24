package bucket

import (
	"net/http"
	"s3/internal/server/utils"
)

func (h *Handler) getBucketLocationHandler(w http.ResponseWriter, r *http.Request) {
	utils.S3Response(w, utils.GetBucketLocationResponse{})
}
