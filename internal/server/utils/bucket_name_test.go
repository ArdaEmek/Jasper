package utils

import (
	"strings"
	"testing"
)

// Only the length used to be checked, so buckets were created that S3 tools refuse to open.
func TestIsValidBucketName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"abc", true},
		{"my-bucket.2026", true},
		{"admins", true},
		{strings.Repeat("a", 63), true},

		{"", false},
		{"ab", false},
		{strings.Repeat("a", 64), false},
		{"my bucket", false},
		{"My-Bucket", false},
		{"my_bucket", false},
		{"bücket", false},
		{"bucket\n", false},
		{"-bucket", false},
		{"bucket.", false},
		{"my..bucket", false},
		{"192.168.0.1", false},
		{"admin", false},
	}

	for _, c := range cases {
		if got := IsValidBucketName(c.name); got != c.want {
			t.Errorf("%q: want %v, got %v", c.name, c.want, got)
		}
	}
}
