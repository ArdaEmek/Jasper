package server

import (
	"context"
	"errors"
	"log"
	"s3/internal/database"
	"time"
)

// cleanUploads cancels unfinished uploads every hour
func (s *Server) cleanUploads() {
	for {
		s.deleteExpiredUploads()
		time.Sleep(time.Hour)
	}
}

func (s *Server) deleteExpiredUploads() {
	ctx := context.Background()
	uploadIDs, err := s.db.ListExpiredUploads(ctx)
	if err != nil {
		log.Printf("Failed to list expired uploads: %v", err)
		return
	}

	for _, uploadID := range uploadIDs {
		files, err := s.db.DeleteMultipartUpload(ctx, uploadID)
		if errors.Is(err, database.ErrNoSuchUpload) { // Finished or aborted meanwhile
			continue
		}
		if err != nil {
			log.Printf("Failed to delete expired upload %s: %v", uploadID, err)
			continue
		}

		if err := s.fm.DeleteFiles(files); err != nil {
			log.Printf("Failed to delete files of expired upload %s: %v", uploadID, err)
		}
	}
}
