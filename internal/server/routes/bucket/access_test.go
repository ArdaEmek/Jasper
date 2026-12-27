package bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// accessDB has the buckets of takenDB and some unfinished uploads. User 1 is logged in and uploads to /mine/k.
type accessDB struct{ takenDB }

func (*accessDB) GetMultipartUpload(_ context.Context, uploadID string) (*database.MultipartUpload, error) {
	return map[string]*database.MultipartUpload{
		"right":        {BucketName: "mine", ObjectKey: "k", UserID: 1},
		"other-bucket": {BucketName: "theirs", ObjectKey: "k", UserID: 1},
		"other-file":   {BucketName: "mine", ObjectKey: "other", UserID: 1},
		"other-user":   {BucketName: "mine", ObjectKey: "k", UserID: 2},
	}[uploadID], nil
}

func (*accessDB) ListMultipartUploadParts(context.Context, string, int, int) ([]database.MultipartUploadPart, error) {
	return []database.MultipartUploadPart{
		{PartNumber: 1, ETag: "aa", Size: 5 << 20},
		{PartNumber: 2, ETag: "bb", Size: 5 << 20},
		{PartNumber: 3, ETag: "cc", Size: 1},
		{PartNumber: 4, ETag: "dd", Size: 1},
	}, nil
}

func (*accessDB) CreateMultipartUpload(context.Context, string, string, string, int, string, string, string, string, string, map[string]string, bool) error {
	return nil
}

func (*accessDB) SaveMultipartUploadPart(context.Context, string, int, string, int64, string) (*string, error) {
	return nil, nil
}

func (*accessDB) CompleteMultipartUpload(context.Context, string, map[int]string, database.Object, []database.ObjectSegment, *database.WriteCondition) ([]string, []string, error) {
	return nil, nil, nil
}

func (*accessDB) DeleteMultipartUpload(context.Context, string) ([]string, error) {
	return nil, nil
}

// These rules always worked, but deleting them didn't break any test.
func TestAccess(t *testing.T) {
	const deleteBody = "<Delete><Object><Key>k</Key></Object></Delete>"
	completeBody := func(parts ...string) string {
		body := ""
		for _, part := range parts {
			number, etag, _ := strings.Cut(part, " ")
			body += "<Part><PartNumber>" + number + "</PartNumber><ETag>" + etag + "</ETag></Part>"
		}
		return "<CompleteMultipartUpload>" + body + "</CompleteMultipartUpload>"
	}

	type testCase struct{ method, path, expectedOwner, body, want string } // An empty want means it is allowed
	cases := []testCase{
		{http.MethodDelete, "/mine/k", "1", "", ""},
		{http.MethodDelete, "/mine/k", "2", "", "AccessDenied"},
		{http.MethodPost, "/mine?delete", "1", deleteBody, ""},
		{http.MethodPost, "/mine?delete", "2", deleteBody, "AccessDenied"},

		// These used to ignore the expected owner
		{http.MethodPut, "/mine/k", "2", "", "AccessDenied"},
		{http.MethodHead, "/mine/k", "1", "", ""},
		{http.MethodHead, "/mine/k", "2", "", "AccessDenied"},
		{http.MethodGet, "/mine", "2", "", "AccessDenied"},
		{http.MethodDelete, "/mine", "2", "", "AccessDenied"},

		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("1 aa", "2 bb", "3 cc"), ""},
		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("1 aa", "2 xx"), "InvalidPart"},
		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("1 aa", "5 ee"), "InvalidPart"},
		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("3 cc", "4 dd"), "EntityTooSmall"},
		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("2 bb", "1 aa"), "InvalidPartOrder"},
		{http.MethodPost, "/mine/k?uploadId=right", "", completeBody("1 aa", "1 aa"), "InvalidPartOrder"},

		{http.MethodPut, "/mine/k?partNumber=10000&uploadId=right", "", "", ""},
		{http.MethodPut, "/mine/k?partNumber=10001&uploadId=right", "", "", "InvalidArgument"},
		{http.MethodPut, "/mine/k?partNumber=0&uploadId=right", "", "", "InvalidArgument"},
		{http.MethodPut, "/mine/k?partNumber=x&uploadId=right", "", "", "InvalidArgument"},
	}

	// Another user's bucket
	for bucket, want := range map[string]string{"/mine": "", "/theirs": "AccessDenied"} {
		cases = append(cases,
			testCase{http.MethodGet, bucket, "", "", want},
			testCase{http.MethodDelete, bucket, "", "", want},
			testCase{http.MethodPut, bucket + "/k", "", "", want},
			testCase{http.MethodDelete, bucket + "/k", "", "", want},
			testCase{http.MethodPost, bucket + "/k?uploads", "", "", want},
			testCase{http.MethodPost, bucket + "?delete", "", deleteBody, want},
		)
	}

	// Another upload
	for uploadID, want := range map[string]string{"right": "", "other-bucket": "AccessDenied", "other-file": "AccessDenied", "other-user": "AccessDenied"} {
		for _, method := range []string{http.MethodPut, http.MethodPost, http.MethodGet, http.MethodDelete} {
			cases = append(cases, testCase{method, "/mine/k?partNumber=1&uploadId=" + uploadID, "", completeBody("1 aa"), want})
		}
	}

	for _, c := range cases {
		r := httptest.NewRequest(c.method, "http://localhost"+c.path, strings.NewReader(c.body))
		r.Header.Set("Authorization", "x")
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
		r.Header.Set("X-Amz-Expected-Bucket-Owner", c.expectedOwner)

		w := httptest.NewRecorder()
		(&Handler{db: &accessDB{}}).ServeHTTP(w, r)
		if c.want == "" && w.Code >= 300 {
			t.Errorf("%s %s: want it allowed, got %d %s", c.method, c.path, w.Code, w.Body)
		}
		if c.want != "" && !strings.Contains(w.Body.String(), "<Code>"+c.want+"</Code>") {
			t.Errorf("%s %s, owner %q, %s: want %s, got %d %s", c.method, c.path, c.expectedOwner, c.body, c.want, w.Code, w.Body)
		}
	}
}
