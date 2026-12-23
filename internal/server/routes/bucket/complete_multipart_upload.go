package bucket

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"time"

	"github.com/segmentio/ksuid"
)

func (h *Handler) completeMultipartUploadHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	user, _ := r.Context().Value("user").(*database.User)

	key := r.PathValue("key")
	query := r.URL.Query()
	uploadID := query.Get("uploadId")

	// Parse XML Payload
	var completeReq utils.CompleteMultipartUploadRequest
	reader := http.MaxBytesReader(w, r.Body, 2<<20) // 2MB
	body := utils.NewIdleReader(w, reader, 30*time.Second)
	decoder := xml.NewDecoder(body)
	if err := decoder.Decode(&completeReq); err != nil || len(completeReq.Parts) == 0 {
		utils.S3Fail(w, r, "MalformedXML", "The XML that you provided was not well formed or did not validate against our published schema.")
		return
	}

	cond := database.WriteCondition{IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match")}
	if cond.IfNoneMatch != "" && cond.IfNoneMatch != "*" {
		utils.S3Fail(w, r, "NotImplemented", "Only If-None-Match: * is supported")
		return
	}

	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		utils.S3Fail(w, r, "NoSuchUpload", "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.")
		return
	}

	if mu.BucketName != bucket.Name || mu.ObjectKey != key || mu.UserID != user.Id {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	// Fetch all parts
	dbParts, err := h.db.ListMultipartUploadParts(r.Context(), uploadID, 0, 10000)
	if err != nil {
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	dbPartsMap := make(map[int]database.MultipartUploadPart, len(dbParts))
	for _, p := range dbParts {
		dbPartsMap[p.PartNumber] = p
	}

	// Validate parts
	var totalSize int64
	for i, reqPart := range completeReq.Parts {
		if i > 0 && reqPart.PartNumber <= completeReq.Parts[i-1].PartNumber {
			utils.S3Fail(w, r, "InvalidPartOrder", "The list of parts was not in ascending order. The parts list must be specified in order by part number.")
			return
		}

		dbPart, exists := dbPartsMap[reqPart.PartNumber]
		if !exists {
			utils.S3Fail(w, r, "InvalidPart", "One or more of the specified parts could not be found.")
			return
		}

		// Stripping quotes from ETag
		cleanReqETag := reqPart.ETag
		if len(cleanReqETag) >= 2 && cleanReqETag[0] == '"' && cleanReqETag[len(cleanReqETag)-1] == '"' {
			cleanReqETag = cleanReqETag[1 : len(cleanReqETag)-1]
		}

		if cleanReqETag != dbPart.ETag {
			utils.S3Fail(w, r, "InvalidPart", "The part ETag does not match what was uploaded.")
			return
		}

		// Size check, parts must be > 5MB except for the last part
		isLastPart := i == len(completeReq.Parts)-1
		if !isLastPart && dbPart.Size < 5*1024*1024 {
			utils.S3Fail(w, r, "EntityTooSmall", "Your proposed upload is smaller than the minimum allowed object size.")
			return
		}

		totalSize += dbPart.Size
	}

	fs := filesystem.GetInstance()
	if fs == nil {
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	segs := make([]database.ObjectSegment, 0, len(completeReq.Parts))
	used := make(map[int]string, len(completeReq.Parts))
	hash := md5.New()
	var start int64
	for _, rp := range completeReq.Parts {
		p := dbPartsMap[rp.PartNumber]
		segs = append(segs, database.ObjectSegment{FileID: p.FileID, Size: p.Size, Start: start})
		used[p.PartNumber] = p.FileID
		start += p.Size

		raw, err := hex.DecodeString(p.ETag)
		if err != nil {
			log.Printf("bad stored etag for part %d: %v", p.PartNumber, err)
			utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
			return
		}
		hash.Write(raw)
	}

	finalEtag := fmt.Sprintf("%s-%d", hex.EncodeToString(hash.Sum(nil)), len(completeReq.Parts))
	contentType := "application/octet-stream"
	if mu.ContentType != nil && *mu.ContentType != "" {
		contentType = *mu.ContentType
	}
	contentDisp, contentLang := "", ""
	if mu.ContentDisposition != nil {
		contentDisp = *mu.ContentDisposition
	}
	if mu.ContentLanguage != nil {
		contentLang = *mu.ContentLanguage
	}

	replacedFiles, unused, err := h.db.CompleteMultipartUpload(context.WithoutCancel(r.Context()), uploadID, used, database.Object{
		ObjectId:           ksuid.New().String(),
		BucketId:           bucket.Id,
		ObjectKey:          key,
		SizeBytes:          totalSize,
		ContentType:        contentType,
		ContentDisposition: contentDisp,
		ContentLanguage:    contentLang,
		CustomMetadata:     mu.CustomMetadata,
		ETag:               finalEtag,
		IsPublic:           mu.IsPublic,
	}, segs, &cond)

	// on any error the upload and its part files stay, so the client can retry
	switch {
	case errors.Is(err, database.ErrPreconditionFailed):
		utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions you specified did not hold.")
		return
	case errors.Is(err, database.ErrNoSuchKey):
		utils.S3Fail(w, r, "NoSuchKey", "The specified key does not exist.")
		return
	case errors.Is(err, database.ErrNoSuchUpload):
		utils.S3Fail(w, r, "NoSuchUpload", "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.")
		return
	case errors.Is(err, database.ErrPartsChanged):
		utils.S3Fail(w, r, "InvalidPart", "One or more of the specified parts could not be found.")
		return
	case err != nil:
		log.Printf("complete multipart upload: %v", err)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	if err := fs.DeleteFiles(replacedFiles); err != nil {
		log.Printf("cleanup of replaced files: %v", err)
	}
	if err := fs.DeleteFiles(unused); err != nil {
		log.Printf("cleanup of unused files: %v", err)
	}

	locationURL := fmt.Sprintf("http://%s/%s/%s", r.Host, bucket.Name, key)
	utils.S3Response(w, utils.CompleteMultipartUploadResponse{
		Location: locationURL,
		Bucket:   bucket.Name,
		Key:      key,
		ETag:     `"` + finalEtag + `"`,
	})
}
