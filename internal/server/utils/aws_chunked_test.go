package utils

import (
	"io"
	"strings"
	"testing"
)

func TestChunkedReader(t *testing.T) {
	cases := map[string]string{
		"signed":  "5;chunk-signature=ab\r\nhello\r\n6;chunk-signature=cd\r\n world\r\n0;chunk-signature=ef\r\n\r\n",
		"trailer": "5\r\nhello\r\n6\r\n world\r\n0\r\nx-amz-checksum-crc32:abc=\r\n\r\n",
	}
	for name, in := range cases {
		got, err := io.ReadAll(NewChunkedReader(strings.NewReader(in)))
		if err != nil || string(got) != "hello world" {
			t.Fatalf("%s: got %q, %v", name, got, err)
		}
	}

	c := NewChunkedReader(strings.NewReader(cases["trailer"]))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatal(err)
	}
	if c.Trailer.Get("X-Amz-Checksum-Crc32") != "abc=" {
		t.Fatal("trailer not parsed")
	}

	tooManyTrailers := "0\r\n" + strings.Repeat("a:b\r\n", 20) + "\r\n"
	for _, bad := range []string{"5\r\nhel", "zz\r\n", "5\r\nhelloXX0\r\n\r\n", "5\r\nhelloXX\r\n0\r\n\r\n", tooManyTrailers} {
		if _, err := io.ReadAll(NewChunkedReader(strings.NewReader(bad))); err == nil {
			t.Fatalf("%q: want error", bad)
		}
	}
}
