package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// tokenFromBase must return the session token from a PUT to /latest/api/token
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

// IMDSv2-only instances reject unauthenticated GETs with 401 and require the
// session token obtained from PUT /latest/api/token.
func TestDialEC2_IMDSv2Only(t *testing.T) {
	const wantToken = "imdsv2-session-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token":
			if r.Header.Get("X-aws-ec2-metadata-token-ttl-seconds") == "" {
				http.Error(w, "missing ttl", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(wantToken))
		case r.Method == http.MethodGet && r.URL.Path == "/latest/dynamic/instance-identity":
			if r.Header.Get("X-aws-ec2-metadata-token") != wantToken {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	wg := new(sync.WaitGroup)
	wg.Add(1)
	ch := dialEC2FromBase(context.Background(), wg, srv.URL)
	wg.Wait()

	select {
	case got := <-ch:
		if got != "EC2" {
			t.Fatalf("dialEC2FromBase() = %q, want %q", got, "EC2")
		}
	default:
		t.Fatal("expected EC2 to be detected on IMDSv2-only metadata server")
	}
}

// IMDSv1-only instances do not expose /latest/api/token (404), so dialEC2 must
// still succeed with an unauthenticated GET.
func TestDialEC2_IMDSv1Fallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/latest/dynamic/instance-identity" {
			if r.Header.Get("X-aws-ec2-metadata-token") != "" {
				http.Error(w, "unexpected token header", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	wg := new(sync.WaitGroup)
	wg.Add(1)
	ch := dialEC2FromBase(context.Background(), wg, srv.URL)
	wg.Wait()

	select {
	case got := <-ch:
		if got != "EC2" {
			t.Fatalf("dialEC2FromBase() = %q, want %q", got, "EC2")
		}
	default:
		t.Fatal("expected EC2 to be detected on IMDSv1 metadata server")
	}
}

// Non-EC2 or rejecting metadata endpoints must not report EC2.
func TestDialEC2_UnauthorizedWithoutToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/latest/dynamic/instance-identity" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	wg := new(sync.WaitGroup)
	wg.Add(1)
	ch := dialEC2FromBase(context.Background(), wg, srv.URL)
	wg.Wait()

	select {
	case got := <-ch:
		t.Fatalf("unexpected detection result %q", got)
	default:
	}
}
