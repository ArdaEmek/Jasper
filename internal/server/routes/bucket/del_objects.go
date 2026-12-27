package bucket

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"s3/internal/database"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
)

func (h *Handler) delObjectsHandler(w http.ResponseWriter, r *http.Request) {
	bucket, _ := r.Context().Value("bucket").(*database.Bucket)
	apiKey, _ := r.Context().Value("apiKey").(*database.ApiKey)

	if apiKey.PermissionLevel == "read_only" {
		utils.S3Fail(w, r, "AccessDenied", "The provided API key has read-only permissions and cannot modify resources.")
		return
	}

	expectedOwner := cmp.Or(r.Header.Get("X-Amz-Expected-Bucket-Owner"), r.URL.Query().Get("x-amz-expected-bucket-owner"))
	if expectedOwner != "" && expectedOwner != strconv.Itoa(bucket.OwnerId) {
		utils.S3Fail(w, r, "AccessDenied", "Access Denied")
		return
	}

	if !r.URL.Query().Has("delete") {
		utils.S3Fail(w, r, "InvalidArgument", "Missing required query parameter: delete")
		return
	}

	var deleteReq utils.DeleteObjectsRequest
	if err := utils.ReadXMLBody(w, r, &deleteReq); err != nil {
		utils.S3HandleError(w, r, err)
		return
	}

	if len(deleteReq.Objects) == 0 {
		utils.S3Fail(w, r, "InvalidArgument", "No objects specified for deletion.")
		return
	}

	if len(deleteReq.Objects) > 1000 {
		utils.S3Fail(w, r, "MalformedXML", "The XML that you provided was not well formed or did not validate against our published schema.")
		return
	}

	fs := filesystem.GetInstance()
	if fs == nil {
		utils.S3Fail(w, r, "InternalError", "An internal error occurred. Try again.")
		return
	}

	var deleted []utils.DeletedObject
	var errors []utils.DeleteError
	for _, obj := range deleteReq.Objects {
		if obj.Key == "" {
			errors = append(errors, utils.DeleteError{
				Key:     obj.Key,
				Code:    "InvalidArgument",
				Message: "Object key is required.",
			})
			continue
		}

		// Not supported, and ignoring them would delete a file the client wants to keep
		if obj.VersionId != "" || obj.LastModifiedTime != "" {
			errors = append(errors, utils.DeleteError{
				Key:     obj.Key,
				Code:    "NotImplemented",
				Message: "A header that you provided implies functionality that is not implemented.",
			})
			continue
		}

		existingObj, err := h.db.GetObjectByKey(r.Context(), bucket.Id, obj.Key)
		if err != nil {
			log.Printf("Database error getting object: %v", err)
			errors = append(errors, utils.DeleteError{
				Key:     obj.Key,
				Code:    "InternalError",
				Message: "An internal error occurred. Try again.",
			})
			continue
		}

		if existingObj == nil {
			if obj.ETag != "" || obj.Size != nil {
				errors = append(errors, utils.DeleteError{
					Key:     obj.Key,
					Code:    "PreconditionFailed",
					Message: "At least one of the preconditions that you specified did not hold.",
				})
				continue
			}

			if !deleteReq.Quiet {
				deleted = append(deleted, utils.DeletedObject{Key: obj.Key})
			}
			continue
		}

		if obj.ETag != "" && !database.IsEtagMatching(obj.ETag, existingObj.ETag) {
			errors = append(errors, utils.DeleteError{
				Key:     obj.Key,
				Code:    "PreconditionFailed",
				Message: "At least one of the preconditions that you specified did not hold.",
			})
			continue
		}

		if obj.Size != nil {
			if existingObj.SizeBytes != *obj.Size {
				errors = append(errors, utils.DeleteError{
					Key:     obj.Key,
					Code:    "PreconditionFailed",
					Message: "At least one of the preconditions that you specified did not hold.",
				})
				continue
			}
		}

		files, err := h.db.DeleteObject(context.WithoutCancel(r.Context()), existingObj.ObjectId)
		if err != nil {
			log.Printf("Database error deleting object metadata: %v", err)
			errors = append(errors, utils.DeleteError{
				Key:     obj.Key,
				Code:    "InternalError",
				Message: "An internal error occurred. Try again.",
			})
			continue
		}

		if err := fs.DeleteFiles(files); err != nil {
			log.Printf("Failed to delete object files: %v", err)
		}

		if !deleteReq.Quiet {
			deleted = append(deleted, utils.DeletedObject{Key: obj.Key})
		}
	}

	utils.S3Response(w, utils.DeleteObjectsResponse{
		Deleted: deleted,
		Errors:  errors,
	})
}
