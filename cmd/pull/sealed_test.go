package main

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
