package utils

import "testing"

// Without a certificate the server used to stop, it must run without TLS instead.
func TestHasCertificate(t *testing.T) {
	cases := []struct {
		http3, cert, key string
		want             bool
	}{
		{"true", "cert.pem", "key.pem", true},
		{"false", "cert.pem", "key.pem", true}, // Turning off HTTP/3 used to turn off TLS too
		{"true", "", "", false},
		// Half a setup is a mistake, the server must stop with an error and not run without TLS
		{"true", "cert.pem", "", true},
		{"true", "", "key.pem", true},
	}

	for _, c := range cases {
		t.Setenv("HTTP3_ENABLED", c.http3)
		t.Setenv("CERTIFICATE_PUBLIC_KEY", c.cert)
		t.Setenv("CERTIFICATE_PRIVATE_KEY", c.key)
		if got := hasCertificate(); got != c.want {
			t.Errorf("HTTP3_ENABLED %q, certificate %q, key %q: want %v, got %v", c.http3, c.cert, c.key, c.want, got)
		}
	}
}

// Missing or misspelled settings used to get a default without telling anyone.
func TestCheckEnvVariables(t *testing.T) {
	valid := map[string]string{
		"PORT": "8080", "STORAGE_DIR": "./data", "HTTP3_ENABLED": "true",
		"DB_HOST": "localhost", "DB_PORT": "5432", "DB_DATABASE": "jasper",
		"DB_USERNAME": "user", "DB_PASSWORD": "password", "DB_SCHEMA": "public",
		"ADMIN_ENDPOINT_ENABLED": "true", "ADMIN_ENDPOINT_KEY": "secret",
	}
	cases := []struct {
		changed map[string]string
		want    string // Error text, empty if everything is right
	}{
		{nil, ""},
		{map[string]string{"ADMIN_ENDPOINT_ENABLED": "false", "ADMIN_ENDPOINT_KEY": ""}, ""},
		{map[string]string{"PORT": ""}, "PORT must be a number"},
		{map[string]string{"PORT": "80a"}, "PORT must be a number"},
		{map[string]string{"STORAGE_DIR": ""}, "STORAGE_DIR is missing"},
		{map[string]string{"DB_HOST": ""}, "DB_HOST is missing"},
		{map[string]string{"DB_PORT": ""}, "DB_PORT is missing"},
		{map[string]string{"DB_DATABASE": ""}, "DB_DATABASE is missing"},
		{map[string]string{"DB_USERNAME": ""}, "DB_USERNAME is missing"},
		{map[string]string{"DB_PASSWORD": ""}, "DB_PASSWORD is missing"},
		{map[string]string{"DB_SCHEMA": ""}, "DB_SCHEMA is missing"},
		{map[string]string{"HTTP3_ENABLED": ""}, "HTTP3_ENABLED must be true or false"},
		{map[string]string{"ADMIN_ENDPOINT_ENABLED": "yes"}, "ADMIN_ENDPOINT_ENABLED must be true or false"},
		{map[string]string{"ADMIN_ENDPOINT_KEY": ""}, "ADMIN_ENDPOINT_KEY is missing"},
		{map[string]string{"STORAGE_DIR": "", "DB_HOST": ""}, "STORAGE_DIR is missing, DB_HOST is missing"},
	}

	for _, c := range cases {
		for name, value := range valid {
			t.Setenv(name, value)
		}
		for name, value := range c.changed {
			t.Setenv(name, value)
		}

		got := ""
		if err := CheckEnvVariables(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%v: want %q, got %q", c.changed, c.want, got)
		}
	}
}
