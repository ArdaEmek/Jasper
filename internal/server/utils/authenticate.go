package utils

import (
	"net/http"
	"s3/internal/database"
)

// Authenticate checks the signature from the header or the presigned link
func Authenticate(r *http.Request, db database.Service) (*database.User, *database.ApiKey, error) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" && r.URL.Query().Get("X-Amz-Signature") == "" {
		return nil, nil, S3Error{Code: "AccessDenied", Message: "Access Denied"}
	}

	validate := db.ValidateHeaderAuth
	if authHeader == "" {
		validate = db.ValidatePresignedUrl
	}

	user, apiKey, authErr := validate(r.Context(), r)
	if authErr != nil {
		return nil, nil, S3Error{Code: authErr.Code, Message: authErr.Message}
	}

	if user == nil || apiKey == nil {
		return nil, nil, S3Error{Code: "AccessDenied", Message: "Access Denied"}
	}

	return user, apiKey, nil
}
