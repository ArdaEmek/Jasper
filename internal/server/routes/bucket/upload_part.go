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

func (h *Handler) uploadPartHandler(w http.ResponseWriter, r *http.Request) {
	reqID, _ := r.Context().Value("requestID").(string)
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	user, _ := r.Context().Value("user").(*database.User)

	key := r.PathValue("key")
	query := r.URL.Query()
	uploadID := query.Get("uploadId")
	partNumberStr := query.Get("partNumber")

	partNumber, err := strconv.Atoi(partNumberStr)
	if err != nil || partNumber < 1 || partNumber > 10000 {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "InvalidArgument",
			Message:   "Part number must be an integer between 1 and 10000, inclusive",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	mu, err := h.db.GetMultipartUpload(r.Context(), uploadID)
	if err != nil {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "NoSuchUpload",
			Message:   "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	if mu.BucketName != bucket.Name || mu.ObjectKey != key || mu.UserID != user.Id {
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "AccessDenied",
			Message:   "Access Denied",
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

	partID := ksuid.New().String()
	fw, err := fs.WriteFile(partID)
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
		_ = fs.DeleteFile(partID)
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
			_ = fs.DeleteFile(partID)
			utils.S3ErrorResponse(w, utils.S3Error{
				Code:      "InvalidDigest",
				Message:   "The Content-MD5 or checksum value that you specified is not valid.",
				RequestId: reqID,
				Resource:  r.URL.Path,
			})
			return
		}
		if !bytes.Equal(clientMD5, hash.Sum(nil)) {
			_ = fs.DeleteFile(partID)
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
		_ = fs.DeleteFile(partID)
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
		_ = fs.DeleteFile(partID)
		log.Printf("CRC64NVME mismatch: expected %s, got %s", clientCRC64, serverCRC64)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "BadDigest",
			Message:   "The CRC64NVME checksum you specified did not match the calculated checksum.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	oldFileID, err := h.db.SaveMultipartUploadPart(context.WithoutCancel(r.Context()), uploadID, partNumber, etag, sizeBytes, partID)
	if err != nil {
		_ = fs.DeleteFile(partID)
		log.Printf("Database error saving part metadata: %v\n", err)
		utils.S3ErrorResponse(w, utils.S3Error{
			Code:      "InternalError",
			Message:   "An internal error occurred. Try again.",
			RequestId: reqID,
			Resource:  r.URL.Path,
		})
		return
	}

	if oldFileID != nil {
		_ = fs.DeleteFile(*oldFileID)
	}

	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", etag))
	w.Header().Set("X-Amz-Checksum-Crc32", serverCRC32)
	w.WriteHeader(http.StatusOK)
}
