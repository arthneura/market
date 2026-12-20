package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/merkle"
)

const storeTestID = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"

func writeStoreChunks(t *testing.T, dir string, chunks [][]byte) {
	t.Helper()
	d := filepath.Join(dir, storeTestID)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, c := range chunks {
		if err := os.WriteFile(filepath.Join(d, string(rune('0'+i))+".bin"), c, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func rootHexOf(chunks [][]byte) string {
	r := merkle.Root(chunks)
	return hex.EncodeToString(r[:])
}

func TestChunksFromStoreServesMatchingChunks(t *testing.T) {
	dir := t.TempDir()
	chunks := [][]byte{[]byte("company,domain,email"), []byte("a,b,c"), []byte("d,e,f")}
	writeStoreChunks(t, dir, chunks)
	got, err := chunksFromStore(dir, storeTestID, 3, "0x"+strings.ToUpper(rootHexOf(chunks)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || string(got[1]) != "a,b,c" {
		t.Fatalf("unexpected chunks: %q", got)
	}
}

func TestChunksFromStoreRefusesAWrongRoot(t *testing.T) {
	dir := t.TempDir()
	chunks := [][]byte{[]byte("x"), []byte("y")}
	writeStoreChunks(t, dir, chunks)
	if _, err := chunksFromStore(dir, storeTestID, 2, strings.Repeat("ab", 32)); err == nil {
		t.Fatal("chunks that do not match the commitment root must be refused")
	}
}

func TestChunksFromStoreRefusesMissingChunks(t *testing.T) {
	dir := t.TempDir()
	chunks := [][]byte{[]byte("x"), []byte("y")}
	writeStoreChunks(t, dir, chunks)
	if _, err := chunksFromStore(dir, storeTestID, 3, rootHexOf(chunks)); err == nil {
		t.Fatal("a commitment with more chunks than stored must be refused")
	}
	if _, err := chunksFromStore(dir, "ff"+storeTestID[2:], 2, rootHexOf(chunks)); err == nil {
		t.Fatal("an unknown commitment must be refused")
	}
}

func TestChunksFromStoreRefusesBadTotals(t *testing.T) {
	for _, n := range []int64{0, -1, maxStoreChunks + 1} {
		if _, err := chunksFromStore(t.TempDir(), storeTestID, n, strings.Repeat("00", 32)); err == nil {
			t.Fatalf("total %d must be refused", n)
		}
	}
}

func TestCleanStoreID(t *testing.T) {
	if got, err := cleanStoreID("0x" + strings.ToUpper(storeTestID)); err != nil || got != storeTestID {
		t.Fatalf("a valid id must be cleaned: %q %v", got, err)
	}
	for _, bad := range []string{"", "../etc/passwd", storeTestID[:62], storeTestID + "00", "zz" + storeTestID[2:], storeTestID + "/../x"} {
		if _, err := cleanStoreID(bad); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
}

func TestChunkStoreDir(t *testing.T) {
	if chunkStoreDir("") != defaultChunkStore || chunkStoreDir("/x") != "/x" {
		t.Fatal("chunkStoreDir must use the env value or the default")
	}
}
