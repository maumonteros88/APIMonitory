package checker

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbe_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(2 * time.Second)
	result := c.Probe(context.Background(), srv.URL, 0)

	if !result.Success {
		t.Fatalf("Success = false, want true (errorKind=%q)", result.ErrorKind)
	}
	if result.HTTPStatus != http.StatusOK {
		t.Errorf("HTTPStatus = %d, want 200", result.HTTPStatus)
	}
}

func TestProbe_SuccessWithCommit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"Healthy","version":"1.0.0","commit":"25c92cadf3b2f0820dff3f7ba99eaa6cc1d37eda"}`))
	}))
	defer srv.Close()

	c := New(2 * time.Second)
	result := c.Probe(context.Background(), srv.URL, 0)

	if result.Commit != "25c92cadf3b2f0820dff3f7ba99eaa6cc1d37eda" {
		t.Errorf("Commit = %q, want the commit field from the body", result.Commit)
	}
}

func TestProbe_SuccessWithoutCommit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	}))
	defer srv.Close()

	c := New(2 * time.Second)
	result := c.Probe(context.Background(), srv.URL, 0)

	if !result.Success {
		t.Fatalf("Success = false, want true")
	}
	if result.Commit != "" {
		t.Errorf("Commit = %q, want empty for a non-JSON body", result.Commit)
	}
}

func TestProbe_HTTPStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := New(2 * time.Second)
	result := c.Probe(context.Background(), srv.URL, 0)

	if result.Success {
		t.Fatalf("Success = true, want false")
	}
	if result.ErrorKind != "http_status" {
		t.Errorf("ErrorKind = %q, want http_status", result.ErrorKind)
	}
	if result.HTTPStatus != http.StatusServiceUnavailable {
		t.Errorf("HTTPStatus = %d, want 503", result.HTTPStatus)
	}
}

func TestProbe_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	c := New(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	result := c.Probe(ctx, srv.URL, 0)
	elapsed := time.Since(start)

	if result.ErrorKind != "timeout" {
		t.Fatalf("ErrorKind = %q, want timeout", result.ErrorKind)
	}
	if elapsed > 2*time.Second {
		t.Errorf("Probe took %s, want well under 2s (client timeout should abort the 3s handler)", elapsed)
	}
}

func TestProbe_ConnectionRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close() // nothing listens here anymore; dialing it must be refused

	c := New(2 * time.Second)
	result := c.Probe(context.Background(), "http://"+addr+"/", 0)

	if result.ErrorKind != "connection_refused" {
		t.Fatalf("ErrorKind = %q, want connection_refused", result.ErrorKind)
	}
}

func TestProbe_BlockedMetadataEndpoint(t *testing.T) {
	c := New(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	result := c.Probe(ctx, "http://169.254.169.254/", 0)

	if result.ErrorKind != "blocked" {
		t.Fatalf("ErrorKind = %q, want blocked", result.ErrorKind)
	}
	if result.Success {
		t.Fatalf("Success = true, want false")
	}
}

func TestProbe_BlockedUnspecifiedAddress(t *testing.T) {
	c := New(2 * time.Second)
	result := c.Probe(context.Background(), "http://0.0.0.0:1/", 0)

	if result.ErrorKind != "blocked" {
		t.Fatalf("ErrorKind = %q, want blocked", result.ErrorKind)
	}
}

func TestProbe_ExpectedStatus(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
		wantUp   bool
	}{
		{"expected 401, got 401 is up", http.StatusUnauthorized, 401, true},
		{"expected 401, got 200 is down", http.StatusOK, 401, false},
		{"unset, got 401 is down", http.StatusUnauthorized, 0, false},
		{"unset, got 204 is up", http.StatusNoContent, 0, true},
		{"expected 503, got 503 is up", http.StatusServiceUnavailable, 503, true},
		{"expected 200, got 204 is down", http.StatusNoContent, 200, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.got)
				w.Write([]byte(`{"commit":"abc1234"}`))
			}))
			defer srv.Close()

			result := New(2*time.Second).Probe(context.Background(), srv.URL, tt.expected)

			if result.Success != tt.wantUp {
				t.Fatalf("Success = %v, want %v (errorKind=%q)", result.Success, tt.wantUp, result.ErrorKind)
			}
			if result.HTTPStatus != tt.got {
				t.Errorf("HTTPStatus = %d, want the actual code %d", result.HTTPStatus, tt.got)
			}
			if tt.wantUp {
				if result.ErrorKind != "" {
					t.Errorf("ErrorKind = %q, want empty on success", result.ErrorKind)
				}
				// A 204 cannot carry a body, so there is no commit to read.
				if wantCommit := tt.got != http.StatusNoContent; wantCommit && result.Commit != "abc1234" {
					t.Errorf("Commit = %q, want it read on success", result.Commit)
				}
				return
			}
			if result.ErrorKind != "http_status" {
				t.Errorf("ErrorKind = %q, want http_status", result.ErrorKind)
			}
			if result.Commit != "" {
				t.Errorf("Commit = %q, want empty on failure", result.Commit)
			}
		})
	}
}

// A transport failure is a failure even when a specific status is expected.
func TestProbe_ExpectedStatusStillFailsOnTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	addr := srv.Listener.Addr().String()
	srv.Close()

	result := New(2*time.Second).Probe(context.Background(), "http://"+addr+"/", 401)

	if result.Success {
		t.Fatalf("Success = true, want false")
	}
	if result.ErrorKind != "connection_refused" {
		t.Errorf("ErrorKind = %q, want connection_refused", result.ErrorKind)
	}
}
