package utils

import (
	"encoding/json"
	"encoding/xml"
	"log"
	"net/http"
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

func SuccessResponse(w http.ResponseWriter, data interface{}, status int) error {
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

var s3StatusMap = map[string]int{
	// 404 - Not Found
	"NoSuchBucket": http.StatusNotFound,
	"NoSuchKey":    http.StatusNotFound,
	"NoSuchUpload": http.StatusNotFound,

	// 403 - Forbidden
	"AccessDenied":          http.StatusForbidden,
	"SignatureDoesNotMatch": http.StatusForbidden,
	"RequestTimeTooSkewed":  http.StatusForbidden, // Clock drift > 5 mins
	"ExpiredToken":          http.StatusForbidden,
	"InvalidAccessKeyId":    http.StatusForbidden,
	"InvalidToken":          http.StatusForbidden,

	// 400 - Bad Request
	"InvalidBucketName":       http.StatusBadRequest,
	"InvalidArgument":         http.StatusBadRequest,
	"InvalidDigest":           http.StatusBadRequest, // Checksum mismatch
	"BadDigest":               http.StatusBadRequest, // Checksum mismatch
	"BucketAlreadyExists":     http.StatusBadRequest, // Global name conflict
	"BucketAlreadyOwnedByYou": http.StatusBadRequest,
	"EntityTooLarge":          http.StatusBadRequest, // File exceeds max size
	"EntityTooSmall":          http.StatusBadRequest,
	"IncompleteBody":          http.StatusBadRequest,
	"MalformedXML":            http.StatusBadRequest,
	"InvalidURI":              http.StatusBadRequest,
	"MetadataTooLarge":        http.StatusBadRequest,
	"KeyTooLongError":         http.StatusBadRequest,
	"InvalidPartOrder":        http.StatusBadRequest,
	"InvalidPart":             http.StatusBadRequest,

	// 409 - Conflict
	"BucketNotEmpty": http.StatusConflict,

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

func S3Response(w http.ResponseWriter, data interface{}) {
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
	reqID, _ := r.Context().Value("requestID").(string)
	S3Response(w, S3Error{
		Code:      code,
		Message:   message,
		RequestId: reqID,
		Resource:  r.URL.Path,
	})
}
