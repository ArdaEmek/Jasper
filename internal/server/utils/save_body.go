package utils

import (
	"bytes"
	"cmp"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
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
// If it returns an error, no file is left behind
func SaveBody(w http.ResponseWriter, r *http.Request, fs filesystem.FileManager) (*SavedBody, error) {
	const maxBodySize = 5 << 30 // 5GB
	bodyLimit := int64(maxBodySize)
	streaming := strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-")
	if streaming {
		bodyLimit += maxBodySize / 64 // room for chunk size lines and signatures
	}

	if r.ContentLength > bodyLimit {
		return nil, S3Error{Code: "EntityTooLarge", Message: "Your proposed upload exceeds the maximum allowed object size."}
	}

	fileID := ksuid.New().String()
	fw, err := fs.WriteFile(fileID)
	if err != nil {
		return nil, fmt.Errorf("create file: %w", err)
	}
	defer fw.Abort() // removes the file on every return before Close

	md5Hash := md5.New()
	crc32Hash := crc32.NewIEEE()
	multiWriter := io.MultiWriter(fw, md5Hash, crc32Hash)
	signedHash, isBodySigned := database.PayloadHash(r)
	sha256Hash := sha256.New()
	if isBodySigned {
		multiWriter = io.MultiWriter(multiWriter, sha256Hash)
	}

	checksums := map[string]hash.Hash{
		"x-amz-checksum-crc32c":    crc32.New(crc32.MakeTable(crc32.Castagnoli)),
		"x-amz-checksum-crc64nvme": crc64.New(crc64NVME),
		"x-amz-checksum-sha1":      sha1.New(),
		"x-amz-checksum-sha256":    sha256.New(),
	}
	query := r.URL.Query()
	for name, h := range checksums {
		isInTrailer := strings.Contains(strings.ToLower(r.Header.Get("X-Amz-Trailer")), name)
		if isInTrailer || r.Header.Get(name) != "" || query.Get(name) != "" {
			multiWriter = io.MultiWriter(multiWriter, h)
		}
	}
	checksums["x-amz-checksum-crc32"] = crc32Hash

	body := NewIdleReader(w, http.MaxBytesReader(w, r.Body, bodyLimit), 30*time.Second)

	var chunked *ChunkedReader
	var trailer http.Header
	var decodedLen int64
	if streaming {
		decodedLen, err = strconv.ParseInt(r.Header.Get("X-Amz-Decoded-Content-Length"), 10, 64)
		if err != nil || decodedLen < 0 {
			return nil, S3Error{Code: "MissingContentLength", Message: "You must provide the Content-Length HTTP header."}
		}

		if decodedLen > maxBodySize {
			return nil, S3Error{Code: "EntityTooLarge", Message: "Your proposed upload exceeds the maximum allowed object size."}
		}

		chunked = NewChunkedReader(body)
		body = chunked
		trailer = chunked.Trailer
	}

	size, err := io.Copy(multiWriter, body)
	if err != nil {
		var maxBytesError *http.MaxBytesError

		switch {
		case errors.Is(err, ErrBadChunk), errors.Is(err, io.ErrUnexpectedEOF):
			return nil, S3Error{Code: "IncompleteBody", Message: "You did not provide the number of bytes specified by the Content-Length HTTP header."}
		case errors.As(err, &maxBytesError):
			return nil, S3Error{Code: "EntityTooLarge", Message: "Your proposed upload exceeds the maximum allowed object size."}
		case ClientGone(r, err):
			return nil, ErrClientGone
		default:
			return nil, fmt.Errorf("write file: %w", err)
		}
	}

	if chunked != nil && size != decodedLen {
		return nil, S3Error{Code: "IncompleteBody", Message: "You did not provide the number of bytes specified by the Content-Length HTTP header."}
	}

	if isBodySigned && !strings.EqualFold(signedHash, hex.EncodeToString(sha256Hash.Sum(nil))) {
		return nil, S3Error{Code: "XAmzContentSHA256Mismatch", Message: "The provided 'x-amz-content-sha256' header does not match what was computed."}
	}

	md5Sum := md5Hash.Sum(nil)
	if md5Header := r.Header.Get("Content-MD5"); md5Header != "" {
		clientMD5, err := base64.StdEncoding.DecodeString(md5Header)
		if err != nil || len(clientMD5) != md5.Size {
			return nil, S3Error{Code: "InvalidDigest", Message: "The Content-MD5 or checksum value that you specified is not valid."}
		}
		if !bytes.Equal(clientMD5, md5Sum) {
			return nil, S3Error{Code: "BadDigest", Message: "The Content-MD5 or checksum value that you specified did not match what the server received."}
		}
	}

	for name, h := range checksums {
		clientSum := cmp.Or(r.Header.Get(name), query.Get(name), trailer.Get(name))
		serverSum := base64.StdEncoding.EncodeToString(h.Sum(nil))
		if clientSum != "" && clientSum != serverSum {
			log.Printf("%s mismatch: expected %s, got %s", name, clientSum, serverSum)
			return nil, S3Error{Code: "BadDigest", Message: "The Content-MD5 or checksum value that you specified did not match what the server received."}
		}
	}

	if err := fw.Close(); err != nil {
		return nil, fmt.Errorf("close file: %w", err)
	}

	return &SavedBody{FileID: fileID, Size: size, ETag: hex.EncodeToString(md5Sum), CRC32: base64.StdEncoding.EncodeToString(crc32Hash.Sum(nil))}, nil
}
