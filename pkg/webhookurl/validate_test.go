package webhookurl

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateNotifyURL_blocksPrivate(t *testing.T) {
	cases := []string{
		"http://127.0.0.1/hook",
		"http://localhost/hook",
		"http://10.0.0.1/hook",
		"ftp://example.com/hook",
		"not-a-url",
	}
	for _, u := range cases {
		if err := ValidateNotifyURL(u); err == nil {
			t.Fatalf("expected error for %q", u)
		}
	}
}

func TestValidateNotifyURL_allowsPublicHTTPS(t *testing.T) {
	if err := ValidateNotifyURL("https://example.com/webhook"); err != nil {
		t.Fatal(err)
	}
}

func TestNewOutboundHTTPClient_BlocksLoopbackAtDialTimeAndNoRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewOutboundHTTPClient(2 * time.Second)
	if client.Timeout != 2*time.Second {
		t.Fatalf("Timeout = %v, want 2s", client.Timeout)
	}
	if err := client.CheckRedirect(&http.Request{}, nil); err != http.ErrUseLastResponse {
		t.Fatalf("CheckRedirect = %v, want http.ErrUseLastResponse", err)
	}
	// Connect-time ssrfDialer must reject loopback even when ValidateNotifyURL was bypassed.
	resp, err := client.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected connect-time SSRF dialer to block loopback request")
	}
	if !strings.Contains(err.Error(), "outboundguard") {
		t.Fatalf("expected outboundguard error, got: %v", err)
	}
}
