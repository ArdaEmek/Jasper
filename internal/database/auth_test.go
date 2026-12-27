package database

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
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

const testDateFormat = "20060102T150405Z"

func newTestApiKey(t *testing.T, s *service, level string) *ApiKey {
	t.Helper()
	ctx := context.Background()
	user, err := s.CreateUser(ctx, RegisterParams{Name: level, Email: level + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	apiKey, err := s.CreateApiKey(ctx, user.Id, level)
	if err != nil {
		t.Fatal(err)
	}
	return apiKey
}

// signTestRequest signs /bkt/k like a client does.
func signTestRequest(secret, date, scope, method, query, headers, signedHeaders string) string {
	request := method + "\n/bkt/k\n" + query + "\n" + headers + "\n" + signedHeaders + "\nUNSIGNED-PAYLOAD"
	key := "AWS4" + secret
	for part := range strings.SplitSeq(scope, "/") {
		key = hmacSHA256(key, part)
	}
	return hmacHexSHA256(key, "AWS4-HMAC-SHA256\n"+date+"\n"+scope+"\n"+hashSHA256(request))
}

// Without this test, removing one of these checks went unnoticed, and an expired link would have worked forever.
func TestLoginLimits(t *testing.T) {
	const (
		expired    = "Request has expired"
		wrongClock = "The difference between the request time and the server's time is too large."
		notAllowed = "Request method not allowed for this credential scope"
		badSecret  = "The request signature that the server calculated does not match"
	)
	s, _ := newTestDB(t)
	keys := map[string]*ApiKey{"read": newTestApiKey(t, s, "read"), "read_write": newTestApiKey(t, s, "read_write")}

	cases := []struct {
		name, level, method string
		age                 time.Duration // Negative if the client's clock is ahead
		expires, scope      string        // Only for links
		want                string        // Start of the message, empty if the login is accepted
	}{
		{"link", "read", "GET", time.Minute, "3600", "", ""},
		{"link, almost expired", "read", "GET", 59 * time.Minute, "3600", "", ""},
		{"link, expired", "read", "GET", 61 * time.Minute, "3600", "", expired},
		{"link, 7 days", "read", "GET", 6 * 24 * time.Hour, "604800", "", ""},
		{"link, over 7 days", "read", "GET", 0, "604801", "", "Expiration time exceeds maximum allowed"},
		{"link, no number", "read", "GET", 0, "1h", "", "Invalid X-Amz-Expires value"},
		{"link, clock 4 minutes ahead", "read", "GET", -4 * time.Minute, "3600", "", ""},
		{"link, clock 6 minutes ahead", "read", "GET", -6 * time.Minute, "3600", "", wrongClock},
		{"link, upload with read key", "read", "PUT", 0, "3600", "", notAllowed},
		{"link, upload with read scope", "read_write", "PUT", 0, "3600", "read", notAllowed},
		{"link, upload with write scope", "read_write", "PUT", 0, "3600", "write", ""},
		{"link, wrong secret", "wrong secret", "GET", 0, "3600", "", badSecret},

		{"header", "read", "GET", 0, "", "", ""},
		{"header, 4 minutes old", "read", "GET", 4 * time.Minute, "", "", ""},
		{"header, 6 minutes old", "read", "GET", 6 * time.Minute, "", "", wrongClock},
		{"header, clock 6 minutes ahead", "read", "GET", -6 * time.Minute, "", "", wrongClock},
		{"header, upload with read key", "read", "PUT", 0, "", "", notAllowed},
		{"header, wrong secret", "wrong secret", "GET", 0, "", "", badSecret},
	}

	for _, c := range cases {
		apiKey, secret := keys["read"], "wrong"
		if c.level != "wrong secret" {
			apiKey, secret = keys[c.level], keys[c.level].SecretKey
		}
		date := time.Now().UTC().Add(-c.age).Format(testDateFormat)
		scope := date[:8] + "/us-east-1/s3/aws4_request"
		r := httptest.NewRequest(c.method, "/bkt/k", nil)
		r.Host = "localhost"

		validate := s.ValidateHeaderAuth
		if c.expires != "" {
			validate = s.ValidatePresignedUrl
			query := url.Values{
				"X-Amz-Algorithm": {"AWS4-HMAC-SHA256"}, "X-Amz-Credential": {apiKey.AccessKey + "/" + scope},
				"X-Amz-Date": {date}, "X-Amz-Expires": {c.expires}, "X-Amz-SignedHeaders": {"host"},
			}
			if c.scope != "" {
				query.Set("X-Amz-Scope", c.scope)
			}
			signature := signTestRequest(secret, date, scope, c.method, query.Encode(), "host:localhost\n", "host")
			r.URL.RawQuery = query.Encode() + "&X-Amz-Signature=" + signature
		} else {
			signature := signTestRequest(secret, date, scope, c.method, "", "host:localhost\nx-amz-date:"+date+"\n", "host;x-amz-date")
			r.Header.Set("X-Amz-Date", date)
			r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
			r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+apiKey.AccessKey+"/"+scope+", SignedHeaders=host;x-amz-date, Signature="+signature)
		}

		got := ""
		if _, _, authErr := validate(context.Background(), r); authErr != nil {
			got = authErr.Message
		}
		if (got == "") != (c.want == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: want %q, got %q", c.name, c.want, got)
		}
	}
}

// Only presigned links refused unsigned headers. In the normal login, an added x-amz-acl made a private file public.
func TestHeaderAuthUnsignedHeader(t *testing.T) {
	s, _ := newTestDB(t)
	apiKey := newTestApiKey(t, s, "read_write")
	date := time.Now().UTC().Format(testDateFormat)
	scope := date[:8] + "/us-east-1/s3/aws4_request"
	signature := signTestRequest(apiKey.SecretKey, date, scope, "PUT", "", "host:localhost\nx-amz-date:"+date+"\n", "host;x-amz-date")

	cases := []struct{ addedHeader, want string }{
		{"", ""},
		{"Content-Type", ""},
		{"X-Amz-Acl", "AccessDenied"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPut, "/bkt/k", nil)
		r.Host = "localhost"
		r.Header.Set("X-Amz-Date", date)
		r.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")
		r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+apiKey.AccessKey+"/"+scope+", SignedHeaders=host;x-amz-date, Signature="+signature)
		if c.addedHeader != "" {
			r.Header.Set(c.addedHeader, "public-read")
		}

		got := ""
		if _, _, authErr := s.ValidateHeaderAuth(context.Background(), r); authErr != nil {
			got = authErr.Code
		}
		if got != c.want {
			t.Errorf("added header %q: want %q, got %q", c.addedHeader, c.want, got)
		}
	}
}

// Postgres refuses these characters, so an access key with them used to cause a 500 without any login.
func TestBrokenAccessKey(t *testing.T) {
	s, _ := newTestDB(t)
	for _, accessKey := range []string{"unknown", "\x00", "\xff"} {
		if user, apiKey, err := s.GetUserByApiKey(context.Background(), accessKey); user != nil || apiKey != nil || err != nil {
			t.Errorf("%q: want no user and no error, got %v, %v, %v", accessKey, user, apiKey, err)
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
