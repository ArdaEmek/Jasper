package bucket

import (
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) getObjectAclHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	user, _ := r.Context().Value("user").(*database.User)

	obj, err := h.db.GetObjectByKey(r.Context(), bucket.Id, r.PathValue("key"))
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if obj == nil {
		utils.S3Fail(w, r, "NoSuchKey", "The specified key does not exist.")
		return
	}

	owner := utils.BucketOwner{ID: strconv.Itoa(user.Id), DisplayName: user.Name}
	grants := []utils.Grant{{
		Grantee:    utils.Grantee{Namespace: utils.XSINamespace, Type: "CanonicalUser", ID: owner.ID},
		Permission: "FULL_CONTROL",
	}}
	if obj.IsPublic {
		grants = append(grants, utils.Grant{
			Grantee:    utils.Grantee{Namespace: utils.XSINamespace, Type: "Group", URI: "http://acs.amazonaws.com/groups/global/AllUsers"},
			Permission: "READ",
		})
	}

	utils.S3Response(w, utils.GetObjectAclResponse{Owner: owner, Grants: grants})
}
