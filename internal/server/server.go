package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"s3/internal/filesystem"
	"s3/internal/server/utils"
	"strconv"
	"time"

	_ "github.com/joho/godotenv/autoload"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"s3/internal/database"
)

type Server struct {
	port int
	db   database.Service
	fm   filesystem.FileManager

	http3Server  *http3.Server
	http3Enabled bool
}

func NewServer() (*http.Server, *http3.Server, error) {
	if err := utils.CheckEnvVariables(); err != nil {
		return nil, nil, fmt.Errorf("check settings: %w", err)
	}

	port, _ := strconv.Atoi(os.Getenv("PORT")) // Checked above
	fm, err := filesystem.New(os.Getenv("STORAGE_DIR"))
	if err != nil {
		return nil, nil, fmt.Errorf("initialize storage: %w", err)
	}

	NewServer := &Server{
		port:         port,
		fm:           fm,
		http3Enabled: utils.IsHTTP3Enabled,

		db: database.New(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := NewServer.db.Ping(ctx); err != nil {
		return nil, nil, fmt.Errorf("connect to database: %w", err)
	}

	var tlsConfig *tls.Config
	if utils.IsHTTP3Enabled {
		cert := os.Getenv("CERTIFICATE_PUBLIC_KEY")
		key := os.Getenv("CERTIFICATE_PRIVATE_KEY")
		tlsCert, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, nil, fmt.Errorf("load TLS certificate and key: %w", err)
		}

		tlsConfig = &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{tlsCert},
		}
	}

	// HTTP1 Server
	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", NewServer.port),
		Handler:           NewServer.RegisterRoutes(),
		IdleTimeout:       time.Minute,
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         tlsConfig,
	}

	var http3Server *http3.Server
	if utils.IsHTTP3Enabled {
		http3Server = &http3.Server{
			Addr:              fmt.Sprintf(":%d", NewServer.port),
			Handler:           NewServer.RegisterRoutes(),
			TLSConfig:         http3.ConfigureTLSConfig(tlsConfig),
			ReadHeaderTimeout: 10 * time.Second,
			QUICConfig:        &quic.Config{},
		}
		NewServer.http3Server = http3Server
	}

	go NewServer.cleanUploads()

	return httpServer, http3Server, nil
}

func IsHTTP3Enabled() bool {
	return utils.IsHTTP3Enabled
}
