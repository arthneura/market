package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func localServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGuardBlocksLoopbackByDefault(t *testing.T) {
	srv := localServer(t)
	_, err := newGuardedClient(3*time.Second, false).Get(srv.URL)
	if err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("a loopback server must be refused, got %v", err)
	}
}

func TestGuardAllowsLoopbackWithTheDevFlag(t *testing.T) {
	srv := localServer(t)
	resp, err := newGuardedClient(3*time.Second, true).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

// A harmless-looking name that resolves to a loopback address must be refused
// at connect time: this is what stops DNS rebinding.
func TestGuardBlocksANameThatResolvesToLoopback(t *testing.T) {
	srv := localServer(t)
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	_, err := newGuardedClient(3*time.Second, false).Get("http://localhost:" + port)
	if err == nil {
		t.Fatal("localhost must be refused after it is resolved")
	}
}

func TestGuardControlChecksTheResolvedAddress(t *testing.T) {
	check := guardControl(false)
	for _, addr := range []string{"127.0.0.1:80", "10.0.0.5:80", "192.168.1.1:443", "169.254.169.254:80", "[::1]:443", "[fd00::1]:443", "[::ffff:127.0.0.1]:80", "garbage"} {
		if err := check("tcp", addr, nil); err == nil {
			t.Errorf("%s should be refused", addr)
		}
	}
	for _, addr := range []string{"93.184.216.34:443", "[2606:4700:4700::1111]:443"} {
		if err := check("tcp", addr, nil); err != nil {
			t.Errorf("%s should be allowed: %v", addr, err)
		}
	}
	if err := guardControl(true)("tcp", "127.0.0.1:80", nil); err != nil {
		t.Errorf("the dev flag should allow loopback: %v", err)
	}
}

func TestGuardDoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.5/secret", http.StatusFound)
	}))
	defer srv.Close()
	resp, err := newGuardedClient(3*time.Second, true).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("the redirect must be returned, not followed (status %d)", resp.StatusCode)
	}
}
