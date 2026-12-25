package utils

import (
	"os"
	"strconv"
)

var (
	IsHTTP3Enabled = loadBoolEnv("HTTP3_ENABLED", true)
)

func loadBoolEnv(name string, defaultValue bool) bool {
	value, ok := os.LookupEnv(name)
	if !ok {
		return defaultValue
	}

	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return defaultValue
	}

	return parsed
}
