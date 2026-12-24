package utils

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// IsObjectInputValid checks the key and headers against the database limits, before the body is uploaded
// If it returns false, the error is already answered
func IsObjectInputValid(w http.ResponseWriter, r *http.Request, key, contentType, contentLanguage, contentDisposition string) bool {
	if len(key) > 1024 {
		S3Fail(w, r, "KeyTooLongError", "Your key is too long.")
		return false
	}

	// Postgres can't store invalid UTF-8 or zero bytes
	if !utf8.ValidString(key) || strings.Contains(key, "\x00") {
		S3Fail(w, r, "InvalidURI", "The specified URI couldn't be parsed.")
		return false
	}

	if len(contentType) > 255 || len(contentLanguage) > 50 || len(contentType)+len(contentLanguage)+len(contentDisposition) > 2048 {
		S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return false
	}

	if !utf8.ValidString(contentType) || !utf8.ValidString(contentLanguage) || !utf8.ValidString(contentDisposition) {
		S3Fail(w, r, "InvalidArgument", "The specified argument was not valid.")
		return false
	}

	return true
}
