package utils

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"

	"github.com/quic-go/quic-go/http3"
)

func TestClientGone(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{syscall.ECONNRESET, true},
		{syscall.EPIPE, true},
		// HTTP/3 can return the error before the request is cancelled, that used to be logged and answered with 500
		{&http3.Error{Remote: true, ErrorCode: http3.ErrCodeRequestCanceled}, true},
		{fmt.Errorf("read: %w", &http3.Error{Remote: true, ErrorCode: http3.ErrCodeNoError}), true},
		{&http3.Error{ErrorCode: http3.ErrCodeInternalError}, false}, // Our side stopped
		{errors.New("disk is full"), false},
	}

	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPut, "/bkt/k", nil)
		if got := ClientGone(r, c.err); got != c.want {
			t.Errorf("%v: want %v, got %v", c.err, c.want, got)
		}
	}
}
