package bucket

import (
	"fmt"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) getObjectHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	apiKey, _ := r.Context().Value("apiKey").(*database.ApiKey)

	key := r.PathValue("key")
	objectData, err := h.db.GetObjectByKey(r.Context(), bucket.Id, key)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if apiKey == nil && (objectData == nil || !objectData.IsPublic) {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	if objectData == nil {
		utils.S3Fail(w, r, "NoSuchKey", "The specified key does not exist.")
		return
	}

	if apiKey != nil && apiKey.PermissionLevel == "write_only" {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	// checked before the headers below, so the error isn't cached like the file
	ifMatchHeader := r.Header.Get("If-Match")
	if ifMatchHeader != "" && !database.IsEtagMatching(ifMatchHeader, objectData.ETag) {
		utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
		return
	}

	unmodifiedSince, err := http.ParseTime(r.Header.Get("If-Unmodified-Since"))
	if err == nil && ifMatchHeader == "" && objectData.CreatedAt.Truncate(time.Second).After(unmodifiedSince) {
		utils.S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
		return
	}

	if objectData.ContentType != "" {
		w.Header().Set("Content-Type", objectData.ContentType)
	}
	if objectData.ContentDisposition != "" {
		w.Header().Set("Content-Disposition", objectData.ContentDisposition)
	}
	if objectData.ContentLanguage != "" {
		w.Header().Set("Content-Language", objectData.ContentLanguage)
	}
	if objectData.ContentEncoding != "" {
		w.Header().Set("Content-Encoding", objectData.ContentEncoding)
	}
	if objectData.ETag != "" {
		w.Header().Set("ETag", `"`+objectData.ETag+`"`)
	}
	if !objectData.CreatedAt.IsZero() {
		w.Header().Set("Last-Modified", objectData.CreatedAt.UTC().Format(http.TimeFormat))
	}

	if apiKey == nil {
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if objectData.CacheControl != "" {
		w.Header().Set("Cache-Control", objectData.CacheControl)
	}

	// Custom query headers coming from signed requests
	for _, name := range []string{"Cache-Control", "Content-Disposition", "Content-Encoding", "Content-Language", "Content-Type", "Expires"} {
		value := r.URL.Query().Get("response-" + strings.ToLower(name))
		if value == "" {
			continue
		}

		if apiKey == nil {
			utils.S3Fail(w, r, "InvalidRequest", "Request specific response headers cannot be used for anonymous GET requests.")
			return
		}

		w.Header().Set(name, value)
	}

	w.Header().Set("Accept-Ranges", "bytes")

	// Set custom metadata headers
	for metaKey, metaValue := range objectData.CustomMetadata {
		w.Header().Set("x-amz-meta-"+metaKey, metaValue)
	}

	ifNoneMatchHeader := r.Header.Get("If-None-Match")
	if ifNoneMatchHeader != "" && database.IsEtagMatching(ifNoneMatchHeader, objectData.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	modifiedSince, err := http.ParseTime(r.Header.Get("If-Modified-Since"))
	if err == nil && ifNoneMatchHeader == "" && !objectData.CreatedAt.Truncate(time.Second).After(modifiedSince) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	// Return headers if method is HEAD
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(objectData.SizeBytes, 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	fs := filesystem.GetInstance()

	dbSegs, err := h.db.GetObjectSegments(r.Context(), objectData.ObjectId)
	if err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	segs := make([]filesystem.Segment, len(dbSegs))
	for i, s := range dbSegs {
		segs[i] = filesystem.Segment{FileID: s.FileID, Size: s.Size, Start: s.Start}
	}
	sr := fs.NewSegmentedReader(segs)

	size := objectData.SizeBytes
	if sr.Size() != size {
		log.Printf("Segment size mismatch for %s: segments=%d object=%d", objectData.ObjectId, sr.Size(), size)
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	start, length := int64(0), size
	status := http.StatusOK

	ifRange := r.Header.Get("If-Range")
	rangeHeader := r.Header.Get("Range")
	if rangeHeader != "" && (ifRange == "" || ifRange == w.Header().Get("ETag")) {
		if s, e, ok := fs.ParseRange(rangeHeader, size); ok {
			if s >= size {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
				utils.S3Fail(w, r, "InvalidRange", "The requested range cannot be satisfied.")
				return
			}
			start, length = s, e-s+1
			status = http.StatusPartialContent
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", s, e, size))
		}
	}

	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.WriteHeader(status)

	rc := http.NewResponseController(w)
	sr.BeforeChunk = func() {
		_ = rc.SetWriteDeadline(time.Now().Add(3 * time.Minute))
	}

	if err := sr.WriteRange(w, start, length); err != nil && !utils.ClientGone(r, err) {
		log.Printf("Error streaming %s to client: %v", objectData.ObjectId, err)
	}
}
