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

func TestIsEveryAmzHeaderSigned(t *testing.T) {
	cases := []struct {
		name, header, signedHeaders string
		want                        bool
	}{
		{"normal header", "Content-Type", "host", true},
		{"signed", "X-Amz-Acl", "host;x-amz-acl", true},
		{"not signed", "X-Amz-Acl", "host", false},
		{"metadata not signed", "X-Amz-Meta-Author", "host;x-amz-acl", false},
		{"similar name signed", "X-Amz-Acl", "host;x-amz-acl-other", false},
		{"body hash not signed", "X-Amz-Content-Sha256", "host", true},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPut, "/bkt/k", nil)
		r.Header.Set(c.header, "x")
		if got := isEveryAmzHeaderSigned(r, c.signedHeaders); got != c.want {
			t.Errorf("%s: want %v, got %v", c.name, c.want, got)
		}
	}
}

func TestCanonicalHeaderSpaces(t *testing.T) {
	r := httptest.NewRequest(http.MethodPut, "/bkt/k", nil)
	r.Header.Set("Content-Disposition", "  my  file.pdf ")
	want := "content-disposition:my file.pdf\n"
	if got := buildCanonicalHeaders(r, "content-disposition"); got != want {
		t.Errorf("want %q, got %q", want, got)
	}
}

// The lines used to be sorted with their values. "2" and "-" come before ":", so these uploads got SignatureDoesNotMatch.
func TestCanonicalHeaderOrder(t *testing.T) {
	r := httptest.NewRequest(http.MethodPut, "/bkt/k", nil)
	r.Header.Set("X-Amz-Meta-Photo", "a")
	r.Header.Set("X-Amz-Meta-Photo-Big", "b")
	r.Header.Set("X-Amz-Meta-Photo2", "c")
	want := "x-amz-meta-photo:a\nx-amz-meta-photo-big:b\nx-amz-meta-photo2:c\n"
	if got := buildCanonicalHeaders(r, "x-amz-meta-photo;x-amz-meta-photo-big;x-amz-meta-photo2"); got != want {
		t.Errorf("want %q, got %q", want, got)
	}
}

// A name in PermissionLevels that validatePermissions doesn't know would create useless keys.
func TestPermissionLevels(t *testing.T) {
	s := &service{}
	for _, level := range PermissionLevels {
		if !s.validatePermissions(level, http.MethodGet) && !s.validatePermissions(level, http.MethodPut) {
			t.Errorf("%s: want it to allow reading or writing, got neither", level)
		}
	}
}
