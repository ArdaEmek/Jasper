package utils

import (
	"cmp"
	"errors"
	"os"
	"strconv"
	"strings"
)

var (
	IsHTTP3Enabled = loadHTTP3Enabled()
)

// loadHTTP3Enabled turns HTTP/3 and TLS off if there is no certificate. One path is enough to turn them on,
// so a forgotten second path stops the server instead of silently sending everything unencrypted.
func loadHTTP3Enabled() bool {
	hasCertificate := cmp.Or(os.Getenv("CERTIFICATE_PUBLIC_KEY"), os.Getenv("CERTIFICATE_PRIVATE_KEY")) != ""
	return hasCertificate && os.Getenv("HTTP3_ENABLED") == "true"
}

// CheckEnvVariables returns an error with all missing or wrong settings.
func CheckEnvVariables() error {
	var problems []string
	if _, err := strconv.Atoi(os.Getenv("PORT")); err != nil {
		problems = append(problems, "PORT must be a number")
	}

	for _, name := range []string{"STORAGE_DIR", "DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD", "DB_SCHEMA"} {
		if os.Getenv(name) == "" {
			problems = append(problems, name+" is missing")
		}
	}

	for _, name := range []string{"HTTP3_ENABLED", "ADMIN_ENDPOINT_ENABLED"} {
		if value := os.Getenv(name); value != "true" && value != "false" {
			problems = append(problems, name+" must be true or false")
		}
	}

	if os.Getenv("ADMIN_ENDPOINT_ENABLED") == "true" && os.Getenv("ADMIN_ENDPOINT_KEY") == "" {
		problems = append(problems, "ADMIN_ENDPOINT_KEY is missing")
	}

	if len(problems) > 0 {
		return errors.New(strings.Join(problems, ", "))
	}

	return nil
}
