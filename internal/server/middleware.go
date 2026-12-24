package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"time"
)

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Stall connection check
		if r.ContentLength != 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Second))
		}

		// Advertise HTTP/3 support
		if s.http3Enabled && s.http3Server != nil && r.ProtoMajor < 3 {
			s.http3Server.SetQUICHeaders(w.Header())
		}

		// CORS headers
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD")
		h.Set("Access-Control-Allow-Headers", "*, Authorization")
		h.Set("Access-Control-Expose-Headers", "*")
		h.Set("Access-Control-Max-Age", "86400")

		// Handle preflight OPTIONS requests
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		b := make([]byte, 8)
		rand.Read(b)
		id := fmt.Sprintf("%X", b)
		h.Set("x-amz-request-id", id)

		ctx := context.WithValue(r.Context(), "requestID", id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
