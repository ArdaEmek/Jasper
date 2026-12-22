package bucket

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc64"
	"io"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/crc32"

	"github.com/segmentio/ksuid"
)

func (h *Handler) putObjectHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	reqID, _ := r.Context().Value("requestID").(string)
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)

	key := r.PathValue("key")
	contentLanguage := r.Header.Get("Content-Language")
	contentDisposition := r.Header.Get("Content-Disposition")
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	metadataSize := len(contentType) + len(contentLanguage) + len(contentDisposition)
	if metadataSize > 2048 {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "MetadataTooLarge",
			Message:   "Your system metadata exceeds the maximum allowed size (2 KB)",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	customMetadata := make(map[string]string)
	customMetadataSize := 0
	const metaPrefix = "X-Amz-Meta-"
	for key, val := range r.Header {
		if strings.HasPrefix(key, metaPrefix) && len(val) > 0 {
			k := strings.ToLower(key[len(metaPrefix):])
			customMetadata[k] = val[0]
			customMetadataSize += len(k) + len(val[0])
		}
	}

	if customMetadataSize > 2048 {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "MetadataTooLarge",
			Message:   "Your user metadata exceeds the maximum allowed size (2 KB)",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	isPublic := false
	acl := r.Header.Get("X-Amz-Acl")
	if acl == "" {
		acl = query.Get("x-amz-acl")
	}

	switch acl {
	case "", "private":
	case "public-read":
		isPublic = true
	default:
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "NotImplemented",
			Message:   "Only the private and public-read ACLs are supported",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	cond := database.WriteCondition{IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match")}
	if cond.IfNoneMatch != "" && cond.IfNoneMatch != "*" {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "NotImplemented",
			Message:   "Only If-None-Match: * is supported",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	fs := filesystem.GetInstance()
	if fs == nil {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "InternalError",
			Message:   "An internal error occurred. Try again.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	objectID := ksuid.New().String()
	fw, err := fs.WriteFile(objectID)
	if err != nil {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "InternalError",
			Message:   "An internal error occurred. Try again.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	const maxBodySize = 5 << 30 // 5GB
	bodyLimit := int64(maxBodySize)
	if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		bodyLimit += maxBodySize / 64 // room for chunk size lines and signatures
	}

	if r.ContentLength > bodyLimit {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "EntityTooLarge",
			Message:   "Your proposed upload exceeds the maximum allowed size.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	defer fw.Abort()

	hash := md5.New()
	CRC32Hash := crc32.NewIEEE()
	CRC64Hash := crc64.New(crc64NVME)
	multiWriter := io.MultiWriter(fw, hash, CRC32Hash, CRC64Hash)

	body := utils.NewIdleReader(w, http.MaxBytesReader(w, r.Body, bodyLimit), 30*time.Second)

	var chunked *utils.ChunkedReader
	var decodedLen int64
	if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		decodedLen, err = strconv.ParseInt(r.Header.Get("X-Amz-Decoded-Content-Length"), 10, 64)
		if err != nil || decodedLen < 0 {
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "MissingContentLength",
				Message:   "You must provide the Content-Length HTTP header.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
			return
		}

		if decodedLen > maxBodySize {
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "EntityTooLarge",
				Message:   "Your proposed upload exceeds the maximum allowed size.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
			return
		}

		chunked = utils.NewChunkedReader(body)
		body = chunked
	}

	sizeBytes, err := io.Copy(multiWriter, body)
	if err != nil {
		var maxBytesError *http.MaxBytesError

		switch {
		case errors.Is(err, utils.ErrBadChunk), errors.Is(err, io.ErrUnexpectedEOF):
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "IncompleteBody",
				Message:   "You did not provide the number of bytes specified by the Content-Length HTTP header.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		case errors.As(err, &maxBytesError):
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "EntityTooLarge",
				Message:   "Your proposed upload exceeds the maximum allowed size.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		case utils.ClientGone(r, err):
			return
		default:
			log.Printf("Error writing file: %v\n", err)
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "InternalError",
				Message:   "An internal error occurred. Try again.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		}
		return
	}

	if err := fw.Close(); err != nil {
		log.Printf("Error closing file: %v\n", err)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "InternalError",
			Message:   "An internal error occurred. Try again.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	if chunked != nil && sizeBytes != decodedLen {
		_ = fs.DeleteFile(objectID)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "IncompleteBody",
			Message:   "You did not provide the number of bytes specified by the Content-Length HTTP header.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	etag := hex.EncodeToString(hash.Sum(nil))
	if md5Header := r.Header.Get("Content-MD5"); md5Header != "" {
		clientMD5, err := base64.StdEncoding.DecodeString(md5Header)
		if err != nil || len(clientMD5) != md5.Size {
			_ = fs.DeleteFile(objectID)
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "InvalidDigest",
				Message:   "The Content-MD5 or checksum value that you specified is not valid.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
			return
		}
		if !bytes.Equal(clientMD5, hash.Sum(nil)) {
			_ = fs.DeleteFile(objectID)
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "BadDigest",
				Message:   "The Content-MD5 you specified did not match what we received.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
			return
		}
	}

	serverCRC32 := base64.StdEncoding.EncodeToString(CRC32Hash.Sum(nil))
	clientCRC32 := r.Header.Get("X-Amz-Checksum-Crc32")
	if clientCRC32 == "" {
		if chunked != nil {
			clientCRC32 = chunked.Trailer.Get("X-Amz-Checksum-Crc32")
		} else {
			clientCRC32 = query.Get("x-amz-checksum-crc32")
		}
	}

	if clientCRC32 != "" && clientCRC32 != serverCRC32 {
		_ = fs.DeleteFile(objectID)
		log.Printf("CRC32 mismatch: expected %s, got %s", clientCRC32, serverCRC32)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "BadDigest",
			Message:   "The CRC32 checksum you specified did not match the calculated checksum.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	serverCRC64 := base64.StdEncoding.EncodeToString(CRC64Hash.Sum(nil))
	clientCRC64 := r.Header.Get("X-Amz-Checksum-Crc64nvme")
	if clientCRC64 == "" {
		if chunked != nil {
			clientCRC64 = chunked.Trailer.Get("X-Amz-Checksum-Crc64nvme")
		} else {
			clientCRC64 = query.Get("x-amz-checksum-crc64nvme")
		}
	}

	if clientCRC64 != "" && clientCRC64 != serverCRC64 {
		_ = fs.DeleteFile(objectID)
		log.Printf("CRC64NVME mismatch: expected %s, got %s", clientCRC64, serverCRC64)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "BadDigest",
			Message:   "The CRC64NVME checksum you specified did not match the calculated checksum.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	oldFiles, err := h.db.ReplaceObject(context.WithoutCancel(r.Context()), database.Object{
		ObjectId:           objectID,
		BucketId:           bucket.Id,
		ObjectKey:          key,
		SizeBytes:          sizeBytes,
		ContentType:        contentType,
		ContentDisposition: contentDisposition,
		ContentLanguage:    contentLanguage,
		CustomMetadata:     customMetadata,
		ETag:               etag,
		IsPublic:           isPublic,
	}, []database.ObjectSegment{{FileID: objectID, Size: sizeBytes, Start: 0}}, &cond)
	if err != nil {
		_ = fs.DeleteFile(objectID)

		switch {
		case errors.Is(err, database.ErrPreconditionFailed):
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "PreconditionFailed",
				Message:   "At least one of the preconditions you specified did not hold.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		case errors.Is(err, database.ErrNoSuchKey):
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "NoSuchKey",
				Message:   "The specified key does not exist.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		default:
			log.Printf("Database error creating object: %v\n", err)
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "InternalError",
				Message:   "An internal error occurred. Try again.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
		}
		return
	}

	if err := fs.DeleteFiles(oldFiles); err != nil {
		log.Printf("cleanup after overwrite: %v", err)
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", etag))
	w.Header().Set("X-Amz-Checksum-Crc32", serverCRC32)
	w.WriteHeader(http.StatusOK)
}
