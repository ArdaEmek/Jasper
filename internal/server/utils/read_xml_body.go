package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/http"
	"s3/internal/database"
	"strings"
	"time"
)

// ReadXMLBody reads an XML request body and compares the signed hash
// If it returns false, the error is already answered
func ReadXMLBody(w http.ResponseWriter, r *http.Request, v any) bool {
	body := NewIdleReader(w, http.MaxBytesReader(w, r.Body, 2<<20), 30*time.Second) // 2MB
	data, err := io.ReadAll(body)
	if err != nil || xml.Unmarshal(data, v) != nil {
		S3Fail(w, r, "MalformedXML", "The XML that you provided was not well formed or did not validate against our published schema.")
		return false
	}

	sum := sha256.Sum256(data)
	signedHash, isBodySigned := database.PayloadHash(r)
	if isBodySigned && !strings.EqualFold(signedHash, hex.EncodeToString(sum[:])) {
		S3Fail(w, r, "XAmzContentSHA256Mismatch", "The provided 'x-amz-content-sha256' header does not match what was computed.")
		return false
	}

	return true
}
