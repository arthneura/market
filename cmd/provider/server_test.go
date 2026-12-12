package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

func testChunks() [][]byte {
	return [][]byte{[]byte("hello"), []byte("world"), []byte("arth")}
}

func TestDeliverAddrDefaultsToLoopback(t *testing.T) {
	if got := deliverAddr(""); got != "127.0.0.1:8090" {
		t.Fatalf("default must be loopback, got %q", got)
	}
	if got := deliverAddr("0.0.0.0:9000"); got != "0.0.0.0:9000" {
		t.Fatalf("DELIVER_ADDR must win, got %q", got)
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	loopback := []string{"127.0.0.1:8090", "localhost:8090", "[::1]:8090", "127.0.0.5:80"}
	for _, a := range loopback {
		if !isLoopbackAddr(a) {
			t.Errorf("%s should be loopback", a)
		}
	}
	open := []string{":8090", "0.0.0.0:8090", "[::]:8090", "192.168.1.5:8090", "203.0.113.5:8090", "example.com:8090", "garbage", ""}
	for _, a := range open {
		if isLoopbackAddr(a) {
			t.Errorf("%s should not count as loopback", a)
		}
	}
}

func TestHandlerServesRootAndVerifiableChunks(t *testing.T) {
	chunks := testChunks()
	root := merkle.Root(chunks)
	srv := httptest.NewServer(newHandler(chunks, root))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/root")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info struct {
		Root  string `json:"root"`
		Total int    `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Root != hex32(root) || info.Total != len(chunks) {
		t.Fatalf("unexpected /root: %+v", info)
	}

	for i := range chunks {
		r, err := http.Get(srv.URL + "/chunks/" + string(rune('0'+i)))
		if err != nil {
			t.Fatal(err)
		}
		var box deliver.ChunkBox
		if err := json.NewDecoder(r.Body).Decode(&box); err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if box.Index != i {
			t.Fatalf("chunk %d: box says index %d", i, box.Index)
		}
		if !deliver.VerifyBox(box, len(chunks), root) {
			t.Fatalf("chunk %d does not verify against the root", i)
		}
	}
}

func TestHandlerNotFound(t *testing.T) {
	chunks := testChunks()
	srv := httptest.NewServer(newHandler(chunks, merkle.Root(chunks)))
	defer srv.Close()

	for _, path := range []string{"/chunks/3", "/chunks/-1", "/chunks/abc", "/chunks/99999999999999999999", "/nope", "/"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, resp.StatusCode)
		}
	}
}

func TestHandlerOnlyAllowsGet(t *testing.T) {
	chunks := testChunks()
	srv := httptest.NewServer(newHandler(chunks, merkle.Root(chunks)))
	defer srv.Close()

	for _, path := range []string{"/root", "/chunks/0"} {
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status %d, want 405", path, resp.StatusCode)
		}
	}
}

func TestHandlerSetsNosniff(t *testing.T) {
	chunks := testChunks()
	srv := httptest.NewServer(newHandler(chunks, merkle.Root(chunks)))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/root")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("responses must carry X-Content-Type-Options: nosniff")
	}
}

func TestServerHasTimeouts(t *testing.T) {
	s := newServer("127.0.0.1:0", http.NotFoundHandler())
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Fatalf("every timeout must be set: %+v", s)
	}
	if s.MaxHeaderBytes <= 0 || s.MaxHeaderBytes > 64<<10 {
		t.Fatalf("header size must be limited, got %d", s.MaxHeaderBytes)
	}
}

func TestFetchJSON(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ready":true,"total_chunks":3}`))
	}))
	defer ok.Close()
	var s stamp
	if err := fetchJSON(ok.URL, &s); err != nil {
		t.Fatal(err)
	}
	if !s.Ready || s.TotalChunks != 3 {
		t.Fatalf("unexpected stamp: %+v", s)
	}

	notFound := httptest.NewServer(http.NotFoundHandler())
	defer notFound.Close()
	if err := fetchJSON(notFound.URL, &s); err == nil {
		t.Fatal("a non-200 answer must be an error")
	}

	huge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"reason":"` + strings.Repeat("x", 2<<20) + `"}`))
	}))
	defer huge.Close()
	if err := fetchJSON(huge.URL, &s); err == nil {
		t.Fatal("an answer larger than the limit must be an error")
	}
}
