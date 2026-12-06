package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

var testChunks = [][]byte{[]byte("a,1"), []byte("b,2"), []byte("c,3"), []byte("d,4")}
var testLim = limits{MaxChunks: 100, MaxChunkBytes: 1024, MaxTotalBytes: 1 << 20}

func boxFor(j int) deliver.ChunkBox {
	return deliver.EncodeBox(j, testChunks[j], merkle.Proof(testChunks, j))
}

func writeBox(w http.ResponseWriter, box deliver.ChunkBox) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(box)
}

func newServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func TestFetchChunkOK(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/chunks/"))
		writeBox(w, boxFor(n))
	})
	root := merkle.Root(testChunks)
	for i := range testChunks {
		raw, err := fetchChunk(newClient(2*time.Second), srv.URL, i, len(testChunks), root, testLim)
		if err != nil {
			t.Fatalf("chunk %d: %v", i, err)
		}
		if string(raw) != string(testChunks[i]) {
			t.Fatalf("chunk %d: got %q", i, raw)
		}
	}
}

// Provider answers every request with the valid box of chunk 3.
// The box itself verifies, but it is not the chunk we asked for.
func TestFetchChunkRejectsWrongIndex(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeBox(w, boxFor(3))
	})
	root := merkle.Root(testChunks)
	_, err := fetchChunk(newClient(2*time.Second), srv.URL, 0, len(testChunks), root, testLim)
	var vf *verifyFailError
	if !errors.As(err, &vf) {
		t.Fatalf("expected verifyFailError, got %v", err)
	}
	if !strings.Contains(err.Error(), "VERIFY FAIL") {
		t.Fatalf("unexpected message: %v", err)
	}
}

func TestFetchChunkRejectsHugeResponse(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 5<<20)))
	})
	root := merkle.Root(testChunks)
	_, err := fetchChunk(newClient(5*time.Second), srv.URL, 0, len(testChunks), root, testLim)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestFetchChunkTimeout(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		writeBox(w, boxFor(0))
	})
	root := merkle.Root(testChunks)
	_, err := fetchChunk(newClient(50*time.Millisecond), srv.URL, 0, len(testChunks), root, testLim)
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestFetchChunkDoesNotFollowRedirect(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	root := merkle.Root(testChunks)
	_, err := fetchChunk(newClient(2*time.Second), srv.URL, 0, len(testChunks), root, testLim)
	if err == nil {
		t.Fatal("expected error on redirect")
	}
}
