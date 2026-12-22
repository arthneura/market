package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSellerPayload(t *testing.T, dir string, listing string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "payload", listing), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSellerPayloadUsesTheSellersFile(t *testing.T) {
	t.Setenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD", "")
	dir := t.TempDir()
	writeSellerPayload(t, dir, "7", "company,domain,email\nacme,acme.example,a@acme.example\n")
	p, data, src, err := sellerPayload(dir, 7, "csv.v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Chunks) != 2 || string(data) == demoPayload || src != payloadPath(dir, 7) {
		t.Fatalf("chunks=%d src=%q", len(p.Chunks), src)
	}
	if rootMatches(p.RootHex(), "9142ff269362d78a4ed27fae5a2a0a28bc9f9f278508139f45ccad8bb0ef326f") {
		t.Fatal("the seller's own file must not give the demo root")
	}
}

func TestSellerPayloadTwoFilesTwoRoots(t *testing.T) {
	t.Setenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD", "")
	dir := t.TempDir()
	writeSellerPayload(t, dir, "1", "first file")
	writeSellerPayload(t, dir, "2", "second file")
	a, _, _, err := sellerPayload(dir, 1, "bytes.v1")
	if err != nil {
		t.Fatal(err)
	}
	b, _, _, err := sellerPayload(dir, 2, "bytes.v1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Root == b.Root {
		t.Fatal("different files must give different roots")
	}
}

func TestSellerPayloadWithoutAFileSetsNothingUnlessDemoIsAllowed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD", "")
	if _, _, _, err := sellerPayload(dir, 3, "bytes.v1"); err == nil {
		t.Fatal("no file and no demo flag must be an error")
	}
	t.Setenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD", "1")
	p, _, src, err := sellerPayload(dir, 3, "bytes.v1")
	if err != nil {
		t.Fatal(err)
	}
	if src != "demo payload" || !rootMatches(p.RootHex(), "9142ff269362d78a4ed27fae5a2a0a28bc9f9f278508139f45ccad8bb0ef326f") {
		t.Fatalf("the demo payload must give the demo root, got %s from %s", p.RootHex(), src)
	}
}

func TestSellerPayloadRefusesABadFile(t *testing.T) {
	t.Setenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD", "1")
	dir := t.TempDir()
	writeSellerPayload(t, dir, "4", "not,a,valid,csv\n")
	if _, _, _, err := sellerPayload(dir, 4, "csv.v1"); err == nil {
		t.Fatal("a file that breaks the schema must be refused, even with the demo flag")
	}
}

func TestRootMatches(t *testing.T) {
	if !rootMatches("0xABcd", "abcd") || rootMatches("abcd", "abce") || rootMatches("", "") {
		t.Fatal("rootMatches is wrong")
	}
}
