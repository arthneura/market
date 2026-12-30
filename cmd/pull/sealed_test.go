package main

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

func TestFetchLeaves(t *testing.T) {
	leaves := [][32]byte{{1}, {2}, {3}}
	var raw []byte
	for _, l := range leaves {
		raw = append(raw, l[:]...)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"leaves":"%s"}`, hex.EncodeToString(raw))
	}))
	defer srv.Close()
	c := newClient(5 * time.Second)

	if err := fetchLeaves(c, srv.URL, 3, merkle.RootFromLeaves(leaves), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := fetchLeaves(c, srv.URL, 3, [32]byte{9}, t.TempDir()); err == nil {
		t.Fatal("wrong plain_root was accepted")
	}
	if err := fetchLeaves(c, srv.URL, 2, merkle.RootFromLeaves(leaves), t.TempDir()); err == nil {
		t.Fatal("wrong leaf count was accepted")
	}
}

// prove_fraud cannot take a chunk over 1024 bytes, so a sealed pull refuses it.
func TestSealedPullRefusesBadChunkSizes(t *testing.T) {
	for _, c := range []struct {
		size int
		ok   bool
	}{{0, false}, {1, true}, {1024, true}, {1025, false}} {
		chunks := [][]byte{make([]byte, c.size)}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeBox(w, deliver.EncodeBox(0, chunks[0], merkle.Proof(chunks, 0)))
		}))
		_, err := fetchChunk(newClient(5*time.Second), srv.URL, 0, 1, merkle.Root(chunks), sealedLimits(loadLimits()))
		srv.Close()
		if (err == nil) != c.ok {
			t.Errorf("%d bytes: err=%v", c.size, err)
		}
	}
	if got := sealedLimits(limits{MaxChunkBytes: 100}).MaxChunkBytes; got != 100 {
		t.Errorf("a lower limit must stay: %d", got)
	}
}
