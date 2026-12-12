package safeurl

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateRejectsLoopbackAndPrivate(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:8080/x",
		"http://[::1]/x",
		"http://192.168.1.10/",
		"http://10.0.0.5/",
		"http://169.254.169.254/latest/meta-data",
		"file:///etc/passwd",
	} {
		if _, err := Validate(raw); err == nil {
			t.Errorf("%s should be refused", raw)
		}
	}
}

func TestValidateAllowsPublicLiteral(t *testing.T) {
	if _, err := Validate("https://1.1.1.1/hook"); err != nil {
		t.Fatalf("public address refused: %v", err)
	}
}

func TestClientRefusesPrivateDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(2 * time.Second)
	if _, err := client.Get(srv.URL); err == nil {
		t.Fatal("loopback dial must be refused without the test override")
	}
}
