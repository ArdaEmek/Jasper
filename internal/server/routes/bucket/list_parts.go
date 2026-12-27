package bucket

import (
	"net/http"
	"s3/internal/database"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) listPartsHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	key := r.PathValue("key")
	query := r.URL.Query()
	uploadID := query.Get("uploadId")

	maxParts := 1000
	if mpStr := query.Get("max-parts"); mpStr != "" {
		if mp, err := strconv.Atoi(mpStr); err == nil && mp > 0 && mp <= 1000 {
			maxParts = mp
		}
	}

	partNumberMarker := 0
	if pnmStr := query.Get("part-number-marker"); pnmStr != "" {
		if pnm, err := strconv.Atoi(pnmStr); err == nil && pnm >= 0 {
			partNumberMarker = pnm
		}
	}

	if _, err := utils.GetOwnUpload(r, h.db); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	// Fetch maxParts + 1 to determine if truncated
	dbParts, err := h.db.ListMultipartUploadParts(r.Context(), uploadID, partNumberMarker, maxParts+1)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	isTruncated := false
	if len(dbParts) > maxParts {
		isTruncated = true
		dbParts = dbParts[:maxParts]
	}

	var parts []database.MultipartUploadPart
	for _, p := range dbParts {
		parts = append(parts, database.MultipartUploadPart{
			PartNumber: p.PartNumber,
			ETag:       `"` + p.ETag + `"`,
			Size:       p.Size,
			CreatedAt:  p.CreatedAt.UTC(),
		})
	}

	nextPartNumberMarker := 0
	if len(parts) > 0 && isTruncated {
		nextPartNumberMarker = parts[len(parts)-1].PartNumber
	}

	utils.S3Response(w, utils.ListPartsResponse{
		Bucket:               bucket.Name,
		Key:                  key,
		UploadId:             uploadID,
		PartNumberMarker:     partNumberMarker,
		NextPartNumberMarker: nextPartNumberMarker,
		MaxParts:             maxParts,
		IsTruncated:          isTruncated,
		Parts:                parts,
	})
}
