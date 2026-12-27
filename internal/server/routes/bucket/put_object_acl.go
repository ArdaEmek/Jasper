package bucket

import (
	"cmp"
	"context"
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
)

func (h *Handler) putObjectAclHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	if cmp.Or(r.Header.Get("X-Amz-Acl"), r.URL.Query().Get("x-amz-acl")) == "" {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	obj, err := utils.ReadObjectData(r)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if err := h.db.SetObjectAcl(context.WithoutCancel(r.Context()), bucket.Id, obj.ObjectKey, obj.IsPublic); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusOK)
}
