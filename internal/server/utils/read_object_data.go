package utils

import (
	"cmp"
	"net/http"
	"s3/internal/database"
	"strings"
	"unicode/utf8"
)

// ReadObjectData reads the key and headers of an upload and checks them against the limits, before the body is uploaded
// If it returns nil, the error is already answered
func ReadObjectData(w http.ResponseWriter, r *http.Request) *database.Object {
	obj := &database.Object{
		ObjectKey:          r.PathValue("key"),
		ContentType:        cmp.Or(r.Header.Get("Content-Type"), "application/octet-stream"),
		ContentDisposition: r.Header.Get("Content-Disposition"),
		ContentLanguage:    r.Header.Get("Content-Language"),
		ContentEncoding:    contentEncoding(r),
		CacheControl:       r.Header.Get("Cache-Control"),
		CustomMetadata:     make(map[string]string),
	}

	if len(obj.ObjectKey) > 1024 {
		S3Fail(w, r, "KeyTooLongError", "Your key is too long.")
		return nil
	}

	// Postgres can't store invalid UTF-8 or zero bytes
	if !utf8.ValidString(obj.ObjectKey) || strings.Contains(obj.ObjectKey, "\x00") {
		S3Fail(w, r, "InvalidURI", "The specified URI couldn't be parsed.")
		return nil
	}

	headers := strings.Join([]string{obj.ContentType, obj.ContentLanguage, obj.ContentDisposition, obj.ContentEncoding, obj.CacheControl}, " ")
	if len(obj.ContentType) > 255 || len(obj.ContentLanguage) > 50 || len(headers) > 2048 {
		S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return nil
	}

	if !utf8.ValidString(headers) {
		S3Fail(w, r, "InvalidArgument", "The specified argument was not valid.")
		return nil
	}

	customMetadataSize := 0
	const metaPrefix = "x-amz-meta-"

	// Some SDKs put the metadata in presigned links. The headers come last, so they win.
	for _, values := range []map[string][]string{r.URL.Query(), r.Header} {
		for name, val := range values {
			k, isMetadata := strings.CutPrefix(strings.ToLower(name), metaPrefix)
			if isMetadata && len(val) > 0 {
				obj.CustomMetadata[k] = val[0]
				customMetadataSize += len(k) + len(val[0])
			}
		}
	}

	if customMetadataSize > 2048 {
		S3Fail(w, r, "MetadataTooLarge", "Your metadata headers exceed the maximum allowed metadata size.")
		return nil
	}

	switch cmp.Or(r.Header.Get("X-Amz-Acl"), r.URL.Query().Get("x-amz-acl")) {
	case "", "private":
	case "public-read":
		obj.IsPublic = true
	default:
		S3Fail(w, r, "NotImplemented", "A header that you provided implies functionality that is not implemented.")
		return nil
	}

	return obj
}

// contentEncoding returns the encoding of the file.
func contentEncoding(r *http.Request) string {
	var encodings []string
	for v := range strings.SplitSeq(r.Header.Get("Content-Encoding"), ",") {
		v = strings.TrimSpace(v)
		if v != "" && v != "aws-chunked" {
			encodings = append(encodings, v)
		}
	}

	return strings.Join(encodings, ",")
}
