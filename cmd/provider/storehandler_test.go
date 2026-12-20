package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

var missingStoreID = "ff" + storeTestID[2:]

func storeLookupFor(root string, total int64) commitmentLookup {
	return func(id string) (string, int64, error) {
		if id == storeTestID || id == missingStoreID {
			return root, total, nil
		}
		return "", 0, errors.New("unknown commitment")
	}
}

func storeGet(t *testing.T, url string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestStoreHandlerServesACommitmentUnderItsOwnPath(t *testing.T) {
	dir := t.TempDir()
	chunks := [][]byte{[]byte("company,domain,email"), []byte("a,b,c"), []byte("d,e,f")}
	writeStoreChunks(t, dir, chunks)
	srv := httptest.NewServer(newStoreHandler(dir, storeLookupFor(rootHexOf(chunks), 3)))
	defer srv.Close()

	code, body := storeGet(t, srv.URL+"/c/"+storeTestID+"/root")
	if code != http.StatusOK {
		t.Fatalf("/root answered %d", code)
	}
	var info struct {
		Root  string `json:"root"`
		Total int    `json:"total"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	if info.Root != rootHexOf(chunks) || info.Total != 3 {
		t.Fatalf("unexpected /root: %+v", info)
	}

	root := merkle.Root(chunks)
	for i := range chunks {
		code, body = storeGet(t, fmt.Sprintf("%s/c/%s/chunks/%d", srv.URL, storeTestID, i))
		if code != http.StatusOK {
			t.Fatalf("chunk %d answered %d", i, code)
		}
		var box deliver.ChunkBox
		if err := json.Unmarshal(body, &box); err != nil {
			t.Fatal(err)
		}
		if !deliver.VerifyBox(box, len(chunks), root) {
			t.Fatalf("chunk %d does not verify against the commitment root", i)
		}
	}
}

func TestStoreHandlerRefusesWhatItCannotProve(t *testing.T) {
	dir := t.TempDir()
	chunks := [][]byte{[]byte("x"), []byte("y"), []byte("z")}
	writeStoreChunks(t, dir, chunks)
	srv := httptest.NewServer(newStoreHandler(dir, storeLookupFor(rootHexOf(chunks), 3)))
	defer srv.Close()

	for _, p := range []string{
		"/root",
		"/c/not-a-hex-id/root",
		"/c/" + strings.Repeat("ab", 32) + "/root",
		"/c/" + missingStoreID + "/root",
		"/c/" + storeTestID + "/chunks/9",
		"/c/" + storeTestID + "/secret",
	} {
		if code, _ := storeGet(t, srv.URL+p); code != http.StatusNotFound {
			t.Fatalf("%s answered %d, want 404", p, code)
		}
	}
}

func TestStoreHandlerRefusesChunksThatDoNotMatchTheMarketRoot(t *testing.T) {
	dir := t.TempDir()
	writeStoreChunks(t, dir, [][]byte{[]byte("x"), []byte("y"), []byte("z")})
	srv := httptest.NewServer(newStoreHandler(dir, storeLookupFor(strings.Repeat("ab", 32), 3)))
	defer srv.Close()
	if code, _ := storeGet(t, srv.URL+"/c/"+storeTestID+"/root"); code != http.StatusNotFound {
		t.Fatalf("a root that does not match must answer 404, got %d", code)
	}
}
