package utils

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"hash/crc64"
	"io"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"strconv"
	"strings"
	"time"

	"github.com/segmentio/ksuid"
)

// crc64NVME is the checksum aws-cli sends by default
var crc64NVME = crc64.MakeTable(0x9a6c9329ac4bc9b5)

type SavedBody struct {
	FileID string
	Size   int64
	ETag   string
	CRC32  string
}

// SaveBody stores the request body as a new file and checks its size and checksums
// If it returns nil, the error is already answered and no file is left behind
func SaveBody(w http.ResponseWriter, r *http.Request, fs filesystem.FileManager) *SavedBody {
	const maxBodySize = 5 << 30 // 5GB
	bodyLimit := int64(maxBodySize)
	streaming := strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-")
	if streaming {
		bodyLimit += maxBodySize / 64 // room for chunk size lines and signatures
	}

	if r.ContentLength > bodyLimit {
		S3Fail(w, r, "EntityTooLarge", "Your proposed upload exceeds the maximum allowed object size.")
		return nil
	}

	fileID := ksuid.New().String()
	fw, err := fs.WriteFile(fileID)
	if err != nil {
		log.Printf("Error creating file: %v", err)
		S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return nil
	}
	defer fw.Abort() // removes the file on every return before Close

	md5Hash := md5.New()
	crc32Hash := crc32.NewIEEE()
	crc64Hash := crc64.New(crc64NVME)
	multiWriter := io.MultiWriter(fw, md5Hash, crc32Hash, crc64Hash)
	signedHash, isBodySigned := database.PayloadHash(r)
	sha256Hash := sha256.New()
	if isBodySigned {
		multiWriter = io.MultiWriter(multiWriter, sha256Hash)
	}

	body := NewIdleReader(w, http.MaxBytesReader(w, r.Body, bodyLimit), 30*time.Second)

	var chunked *ChunkedReader
	var decodedLen int64
	if streaming {
		decodedLen, err = strconv.ParseInt(r.Header.Get("X-Amz-Decoded-Content-Length"), 10, 64)
		if err != nil || decodedLen < 0 {
			S3Fail(w, r, "MissingContentLength", "You must provide the Content-Length HTTP header.")
			return nil
		}

		if decodedLen > maxBodySize {
			S3Fail(w, r, "EntityTooLarge", "Your proposed upload exceeds the maximum allowed object size.")
			return nil
		}

		chunked = NewChunkedReader(body)
		body = chunked
	}

	size, err := io.Copy(multiWriter, body)
	if err != nil {
		var maxBytesError *http.MaxBytesError

		switch {
		case errors.Is(err, ErrBadChunk), errors.Is(err, io.ErrUnexpectedEOF):
			S3Fail(w, r, "IncompleteBody", "You did not provide the number of bytes specified by the Content-Length HTTP header.")
		case errors.As(err, &maxBytesError):
			S3Fail(w, r, "EntityTooLarge", "Your proposed upload exceeds the maximum allowed object size.")
		case ClientGone(r, err):
			return nil
		default:
			log.Printf("Error writing file: %v", err)
			S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		}
		return nil
	}

	if chunked != nil && size != decodedLen {
		S3Fail(w, r, "IncompleteBody", "You did not provide the number of bytes specified by the Content-Length HTTP header.")
		return nil
	}

	if isBodySigned && !strings.EqualFold(signedHash, hex.EncodeToString(sha256Hash.Sum(nil))) {
		S3Fail(w, r, "XAmzContentSHA256Mismatch", "The provided 'x-amz-content-sha256' header does not match what was computed.")
		return nil
	}

	md5Sum := md5Hash.Sum(nil)
	if md5Header := r.Header.Get("Content-MD5"); md5Header != "" {
		clientMD5, err := base64.StdEncoding.DecodeString(md5Header)
		if err != nil || len(clientMD5) != md5.Size {
			S3Fail(w, r, "InvalidDigest", "The Content-MD5 or checksum value that you specified is not valid.")
			return nil
		}
		if !bytes.Equal(clientMD5, md5Sum) {
			S3Fail(w, r, "BadDigest", "The Content-MD5 or checksum value that you specified did not match what the server received.")
			return nil
		}
	}

	// clients send a checksum as a header, a trailer or a query parameter
	clientChecksum := func(name string) string {
		if v := r.Header.Get(name); v != "" {
			return v
		}
		if chunked != nil {
			return chunked.Trailer.Get(name)
		}
		return r.URL.Query().Get(strings.ToLower(name))
	}

	serverCRC32 := base64.StdEncoding.EncodeToString(crc32Hash.Sum(nil))
	if c := clientChecksum("X-Amz-Checksum-Crc32"); c != "" && c != serverCRC32 {
		log.Printf("CRC32 mismatch: expected %s, got %s", c, serverCRC32)
		S3Fail(w, r, "BadDigest", "The Content-MD5 or checksum value that you specified did not match what the server received.")
		return nil
	}

	serverCRC64 := base64.StdEncoding.EncodeToString(crc64Hash.Sum(nil))
	if c := clientChecksum("X-Amz-Checksum-Crc64nvme"); c != "" && c != serverCRC64 {
		log.Printf("CRC64NVME mismatch: expected %s, got %s", c, serverCRC64)
		S3Fail(w, r, "BadDigest", "The Content-MD5 or checksum value that you specified did not match what the server received.")
		return nil
	}

	if err := fw.Close(); err != nil {
		log.Printf("Error closing file: %v", err)
		S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return nil
	}

	return &SavedBody{FileID: fileID, Size: size, ETag: hex.EncodeToString(md5Sum), CRC32: serverCRC32}
}
