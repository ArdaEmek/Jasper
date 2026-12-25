package server

import (
	"strings"
	"testing"
)

// Without PORT, or with a wrong one, the server used to listen on a random port.
func TestServerPort(t *testing.T) {
	for _, port := range []string{"", "80a"} {
		t.Setenv("PORT", port)
		if _, _, err := NewServer(); err == nil || !strings.Contains(err.Error(), "PORT") {
			t.Errorf("PORT %q: want an error about PORT, got %v", port, err)
		}
	}
}
