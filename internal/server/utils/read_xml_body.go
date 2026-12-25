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
func ReadXMLBody(w http.ResponseWriter, r *http.Request, v any) error {
	body := NewIdleReader(w, http.MaxBytesReader(w, r.Body, 2<<20), 30*time.Second) // 2MB
	data, err := io.ReadAll(body)
	if err != nil || xml.Unmarshal(data, v) != nil {
		return S3Error{Code: "MalformedXML", Message: "The XML that you provided was not well formed or did not validate against our published schema."}
	}

	sum := sha256.Sum256(data)
	signedHash, isBodySigned := database.PayloadHash(r)
	if isBodySigned && !strings.EqualFold(signedHash, hex.EncodeToString(sum[:])) {
		return S3Error{Code: "XAmzContentSHA256Mismatch", Message: "The provided 'x-amz-content-sha256' header does not match what was computed."}
	}

	return nil
}
