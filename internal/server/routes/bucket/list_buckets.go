package bucket

import (
	"net/http"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) listBucketsHandler(w http.ResponseWriter, r *http.Request) {
	user, _, err := utils.Authenticate(r, h.db)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	buckets, err := h.db.ListBucketsByOwnerId(r.Context(), user.Id)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	var bucketInfos []utils.BucketInfo
	for _, bucket := range buckets {
		bucketInfos = append(bucketInfos, utils.BucketInfo{
			Name:         bucket.Name,
			CreationDate: bucket.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
			BucketRegion: bucket.Region,
		})
	}

	utils.S3Response(w, utils.ListBucketsResponse{
		Owner: utils.BucketOwner{
			ID:          strconv.Itoa(user.Id),
			DisplayName: user.Name,
		},
		Buckets: utils.BucketList{
			Buckets: bucketInfos,
		},
	})
}
