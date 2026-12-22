package database

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The canonical query is written by hand, so the test doesn't repeat the code it checks.
func TestVerifySigV4(t *testing.T) {
	const (
		secret = "secret"
		date   = "20261222T120000Z"
		scope  = "20261222/us-east-1/s3/aws4_request"
	)
	sign := func(canonicalQuery, payloadHash string) string {
		request := "GET\n/bkt\n" + canonicalQuery + "\nhost:localhost\n\nhost\n" + payloadHash
		key := "AWS4" + secret
		for _, part := range []string{"20261222", "us-east-1", "s3", "aws4_request"} {
			key = hmacSHA256(key, part)
		}
		return hmacHexSHA256(key, "AWS4-HMAC-SHA256\n"+date+"\n"+scope+"\n"+hashSHA256(request))
	}

	cases := []struct {
		name, query, signedQuery, signedHash string
		presigned, want                      bool
	}{
		{"space in value", "prefix=my+folder%2F", "prefix=my%20folder%2F", emptyPayloadHash, false, true},
		{"plus in value", "prefix=a%2Bb", "prefix=a%2Bb", emptyPayloadHash, false, true},
		{"sorted by key", "a-b=2&a=1", "a=1&a-b=2", emptyPayloadHash, false, true},
		{"presigned without a hash", "prefix=x", "prefix=x", "UNSIGNED-PAYLOAD", true, true},
		{"tampered header auth", "prefix=y", "prefix=x", emptyPayloadHash, false, false},
		{"tampered presigned", "prefix=y", "prefix=x", "UNSIGNED-PAYLOAD", true, false},
	}

	for _, c := range cases {
		signature := sign(c.signedQuery, c.signedHash)
		url := "/bkt?" + c.query
		if c.presigned {
			url += "&X-Amz-Signature=" + signature
		}

		r := httptest.NewRequest(http.MethodGet, url, nil)
		r.Host = "localhost"
		if !c.presigned {
			r.Header.Set("Authorization", "AWS4-HMAC-SHA256")
		}

		if got := (&service{}).verifySigV4(r, signature, secret, date, "host", "AK/"+scope); got != c.want {
			t.Errorf("%s: want %v, got %v", c.name, c.want, got)
		}
	}
}
