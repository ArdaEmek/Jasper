package server

import (
	"net/http"
	"s3/internal/server/routes/admin"
	"s3/internal/server/routes/bucket"
)

func (s *Server) RegisterRoutes() http.Handler {
	adminMux := http.NewServeMux()
	admin.New().RegisterEndpoints(adminMux)

	bucketR := bucket.New()

	return s.corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The pattern is empty if the request isn't for an admin page
		if _, pattern := adminMux.Handler(r); pattern != "" {
			adminMux.ServeHTTP(w, r)
			return
		}

		bucketR.ServeHTTP(w, r)
	}))
}
