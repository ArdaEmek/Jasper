package utils

import (
	"context"
	"errors"
	"net/http"
	"syscall"

	"github.com/quic-go/quic-go/http3"
)

var ErrClientGone = errors.New("client disconnected")

func ClientGone(r *http.Request, err error) bool {
	h3Err, isH3 := errors.AsType[*http3.Error](err)

	return r.Context().Err() != nil ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNRESET) ||
		(isH3 && h3Err.Remote)
}
