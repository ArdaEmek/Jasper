package bucket

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strings"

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
	if err := utils.ReadXMLBody(w, r, &completeReq); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if len(completeReq.Parts) == 0 {
		utils.S3Fail(w, r, "MalformedXML", "The XML that you provided was not well formed or did not validate against our published schema.")
		return
	}

	cond := database.WriteCondition{IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match")}
	if cond.IfNoneMatch != "" && cond.IfNoneMatch != "*" {
		utils.S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return
	}

	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if mu.BucketName != bucket.Name || mu.ObjectKey != key || mu.UserID != user.Id {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	// Fetch all parts
	dbParts, err := h.db.ListMultipartUploadParts(r.Context(), uploadID, 0, 10000)
	if err != nil {
		utils.S3HandleError(w, r, err)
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
			utils.S3Fail(w, r, "InvalidPart", "One or more of the specified parts could not be found. The part might not have been uploaded, or the specified entity tag might not have matched the part's entity tag.")
			return
		}

		// Stripping quotes from ETag
		cleanReqETag := strings.Trim(reqPart.ETag, `"`)
		if cleanReqETag != dbPart.ETag {
			utils.S3Fail(w, r, "InvalidPart", "One or more of the specified parts could not be found. The part might not have been uploaded, or the specified entity tag might not have matched the part's entity tag.")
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
			log.Printf("Bad stored ETag for part %d: %v", p.PartNumber, err)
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
		ContentEncoding:    mu.ContentEncoding,
		CacheControl:       mu.CacheControl,
		CustomMetadata:     mu.CustomMetadata,
		ETag:               finalEtag,
		IsPublic:           mu.IsPublic,
	}, segs, &cond)

	// on any error the upload and its part files stay, so the client can retry
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if err := fs.DeleteFiles(replacedFiles); err != nil {
		log.Printf("Failed to delete replaced files: %v", err)
	}

	if err := fs.DeleteFiles(unused); err != nil {
		log.Printf("Failed to delete unused files: %v", err)
	}

	location := url.URL{Scheme: "http", Host: r.Host, Path: "/" + bucket.Name + "/" + key}
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		location.Scheme = "https"
	}

	utils.S3Response(w, utils.CompleteMultipartUploadResponse{
		Location: location.String(),
		Bucket:   bucket.Name,
		Key:      key,
		ETag:     `"` + finalEtag + `"`,
	})
}
