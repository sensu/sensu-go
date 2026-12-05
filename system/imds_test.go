package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ec2MetadataToken must return the session token from a PUT to /latest/api/token
// and send the TTL header IMDSv2 requires.
func TestEC2MetadataToken_ReturnsSessionToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/latest/api/token" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-aws-ec2-metadata-token-ttl-seconds") == "" {
			http.Error(w, "missing ttl", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("session-token-123\n"))
	}))
	defer srv.Close()

	got := tokenFromBase(context.Background(), srv.URL)
	if got != "session-token-123" {
		t.Fatalf("token = %q, want %q", got, "session-token-123")
	}
}

// On IMDSv1-only instances the token endpoint is absent. The helper must return
// an empty token so the caller makes the plain request (no header) and still works.
func TestEC2MetadataToken_EmptyWhenTokenEndpointMissing(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	if got := tokenFromBase(context.Background(), srv.URL); got != "" {
		t.Fatalf("token = %q, want empty", got)
	}
}
