package utils

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"log"
	"net/http"
	"s3/internal/database"
)

func ErrorResponse(w http.ResponseWriter, message string, status int) {
	data := map[string]string{
		"error": message,
	}

	jsonData, _ := json.Marshal(data)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(jsonData); err != nil {
		log.Printf("Failed to write error response: %v", err)
	}
}

func SuccessResponse(w http.ResponseWriter, data any, status int) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(jsonData)
	return err
}

type S3Error struct {
	XMLName   xml.Name `xml:"Error"`
	Code      string   `xml:"Code"`
	Message   string   `xml:"Message"`
	Resource  string   `xml:"Resource"`
	RequestId string   `xml:"RequestId"`
}

func (e S3Error) Error() string {
	return e.Code + ": " + e.Message
}

var s3StatusMap = map[string]int{
	// 404 - Not Found
	"NoSuchBucket": http.StatusNotFound,
	"NoSuchKey":    http.StatusNotFound,
	"NoSuchUpload": http.StatusNotFound,

	// 403 - Forbidden
	"AccessDenied":          http.StatusForbidden,
	"SignatureDoesNotMatch": http.StatusForbidden,
	"RequestTimeTooSkewed":  http.StatusForbidden, // Clock drift > 5 mins
	"InvalidAccessKeyId":    http.StatusForbidden,
	"InvalidToken":          http.StatusForbidden,

	// 400 - Bad Request
	"InvalidBucketName":         http.StatusBadRequest,
	"InvalidArgument":           http.StatusBadRequest,
	"InvalidDigest":             http.StatusBadRequest, // Checksum mismatch
	"BadDigest":                 http.StatusBadRequest, // Checksum mismatch
	"XAmzContentSHA256Mismatch": http.StatusBadRequest,
	"EntityTooLarge":            http.StatusBadRequest, // File exceeds max size
	"EntityTooSmall":            http.StatusBadRequest,
	"IncompleteBody":            http.StatusBadRequest,
	"MalformedXML":              http.StatusBadRequest,
	"ExpiredToken":              http.StatusBadRequest,
	"InvalidURI":                http.StatusBadRequest,
	"MetadataTooLarge":          http.StatusBadRequest,
	"KeyTooLongError":           http.StatusBadRequest,
	"InvalidPartOrder":          http.StatusBadRequest,
	"InvalidPart":               http.StatusBadRequest,
	"InvalidRequest":            http.StatusBadRequest,

	// 405 - Method Not Allowed
	"MethodNotAllowed": http.StatusMethodNotAllowed,

	// 409 - Conflict
	"BucketNotEmpty":          http.StatusConflict,
	"BucketAlreadyOwnedByYou": http.StatusConflict,
	"BucketAlreadyExists":     http.StatusConflict, // Global name conflict

	// 411 - Length Required
	"MissingContentLength": http.StatusLengthRequired,

	// 412 - Precondition Failed
	"PreconditionFailed": http.StatusPreconditionFailed,

	// 416 - Range Not Satisfiable
	"InvalidRange": http.StatusRequestedRangeNotSatisfiable,

	// 500 - Server Errors
	"InternalError":      http.StatusInternalServerError,
	"ServiceUnavailable": http.StatusServiceUnavailable,

	// 501 - Server Errors
	"NotImplemented": http.StatusNotImplemented,
}

func S3Response(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/xml")

	statusCode := http.StatusOK

	// Check if it's an error message and give the according status code
	if e, ok := data.(S3Error); ok {
		if code, exists := s3StatusMap[e.Code]; exists {
			statusCode = code
		} else {
			statusCode = http.StatusInternalServerError
		}
	}

	w.WriteHeader(statusCode)

	if _, err := w.Write([]byte(xml.Header)); err != nil {
		log.Printf("Failed to write XML header: %v", err)
	}

	xmlData, err := xml.Marshal(data)
	if err != nil {
		log.Printf("Failed to encode S3 response: %v", err)
	} else if _, err := w.Write(xmlData); err != nil {
		log.Printf("Failed to write XML data: %v", err)
	}
}

func S3Fail(w http.ResponseWriter, r *http.Request, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Del("Content-Encoding")
	reqID, _ := r.Context().Value("requestID").(string)
	S3Response(w, S3Error{
		Code:      code,
		Message:   message,
		RequestId: reqID,
		Resource:  r.URL.Path,
	})
}

// S3HandleError answers an error from the database or a helper. Unknown errors are logged and answered as InternalError.
func S3HandleError(w http.ResponseWriter, r *http.Request, err error) {
	var s3Error S3Error

	switch {
	case errors.As(err, &s3Error):
		S3Fail(w, r, s3Error.Code, s3Error.Message)
	case errors.Is(err, ErrClientGone):
		return
	case errors.Is(err, database.ErrNoSuchUpload):
		S3Fail(w, r, "NoSuchUpload", "The specified multipart upload does not exist. The upload ID might not be valid, or the multipart upload might have been aborted or completed.")
	case errors.Is(err, database.ErrNoSuchKey):
		S3Fail(w, r, "NoSuchKey", "The specified key does not exist.")
	case errors.Is(err, database.ErrPreconditionFailed):
		S3Fail(w, r, "PreconditionFailed", "At least one of the preconditions that you specified did not hold.")
	case errors.Is(err, database.ErrBucketExists):
		S3Fail(w, r, "BucketAlreadyExists", "The requested bucket name is not available. The bucket namespace is shared by all users of the system. Specify a different name and try again.")
	case errors.Is(err, database.ErrBucketNotEmpty):
		S3Fail(w, r, "BucketNotEmpty", "The bucket that you tried to delete is not empty.")
	case errors.Is(err, database.ErrPartsChanged):
		S3Fail(w, r, "InvalidPart", "One or more of the specified parts could not be found. The part might not have been uploaded, or the specified entity tag might not have matched the part's entity tag.")
	case database.IsInvalidText(err):
		S3Fail(w, r, "InvalidURI", "The specified URI couldn't be parsed.")
	default:
		log.Printf("%s %q: %v", r.Method, r.URL.Path, err)
		S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
	}
}
