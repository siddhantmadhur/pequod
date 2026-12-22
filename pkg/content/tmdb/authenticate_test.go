package tmdb

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAuthenticate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/authentication" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer valid-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()

	valid := Client{ApiKey: "valid-token", BaseURL: srv.URL}
	if !valid.IsEnabled() {
		t.Fatal("expected IsEnabled() == true")
	}
	if !valid.Authenticate() {
		t.Fatal("expected Authenticate() == true with valid token")
	}

	invalid := Client{ApiKey: "bad-token", BaseURL: srv.URL}
	if invalid.Authenticate() {
		t.Fatal("expected Authenticate() == false with invalid token")
	}
}

func TestAuthenticate_DisabledNoHTTP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	disabled := Client{ApiKey: "", BaseURL: srv.URL}
	if disabled.IsEnabled() {
		t.Fatal("expected IsEnabled() == false")
	}
	if disabled.Authenticate() {
		t.Fatal("expected Authenticate() == false")
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests, got %d", hits.Load())
	}
}
